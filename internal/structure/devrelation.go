// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// LocationDevices is the devices of a location as the gateway lists them.
type LocationDevices struct {
	// Items are the devices, sorted by individual address.
	Items []Entry
	// Reliable reports that an empty list can be trusted: a gateway that
	// delivers devices of locations answered. Gateways before #119 answer
	// every location with an empty list, so an empty list proves nothing.
	Reliable bool
	// Checking reports that the check is still running; ask again soon.
	Checking bool
}

// devicesVerdict is what is known about /locations/{id}/devices.
type devicesVerdict int

const (
	verdictUnknown devicesVerdict = iota
	// verdictUsable: some location returned a device, or no device exists.
	verdictUsable
	// verdictUnusable: no location returned a device, although devices exist.
	verdictUnusable
	// verdictUndecided: reads failed before a device was found.
	verdictUndecided
)

// devicesRelation decides once per cache period of the location list, for
// all sessions, whether the devices of a location are usable (spec 3.9). The
// gateway version is not used: the data decides.
type devicesRelation struct {
	s *Service

	mu      sync.Mutex
	key     time.Time
	verdict devicesVerdict
	at      time.Time
	cur     chan struct{}
}

// LocationDevices reads the devices of a location. ErrNotAvailable means the
// gateway does not know the route. It is not cached, but the decision
// whether an empty list can be trusted is.
func (s *Service) LocationDevices(ctx context.Context, id string) (LocationDevices, error) {
	items, err := s.readMany(ctx, "locations", id, "devices", decodeDevice, 0)
	if err != nil {
		return LocationDevices{}, err
	}
	sortEntries(items, lessDevice)
	if len(items) > 0 {
		s.devRel.found(ctx)
		return LocationDevices{Items: items, Reliable: true}, nil
	}
	verdict, checking := s.devRel.check(ctx)
	return LocationDevices{Reliable: verdict == verdictUsable, Checking: checking}, nil
}

// found records that a location returned a device.
func (d *devicesRelation) found(ctx context.Context) {
	snap := d.s.locations.Snapshot(ctx, false)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.period(snap.Fetched)
	d.verdict, d.at = verdictUsable, d.s.locations.now()
}

// period starts a new decision when the location list changed. d.mu is held.
func (d *devicesRelation) period(key time.Time) {
	if d.key != key {
		d.key, d.verdict = key, verdictUnknown
	}
}

// check returns the verdict of the current period; while the probe runs it
// waits for it as long as ctx allows and reports checking when it is not done.
func (d *devicesRelation) check(ctx context.Context) (devicesVerdict, bool) {
	snap := d.s.locations.Snapshot(ctx, false)
	if len(snap.Items) == 0 {
		return verdictUnknown, snap.Pending || snap.Scanning
	}
	d.mu.Lock()
	d.period(snap.Fetched)
	if d.verdict == verdictUndecided && d.s.locations.now().Sub(d.at) >= d.s.locations.errTTL {
		d.verdict = verdictUnknown
	}
	if d.verdict == verdictUnknown && d.cur == nil {
		done := make(chan struct{})
		d.cur = done
		ids := make([]string, len(snap.Items))
		for i, e := range snap.Items {
			ids[i] = e.ID
		}
		go d.probe(done, snap.Fetched, ids)
	}
	wait := d.cur
	d.mu.Unlock()

	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.key != snap.Fetched {
		return verdictUnknown, true
	}
	// Unknown means the probe is still running, or the one waited for belonged
	// to an older location list: ask again.
	return d.verdict, d.verdict == verdictUnknown
}

// probe reads the devices of the locations until one returns a device.
func (d *devicesRelation) probe(done chan struct{}, key time.Time, ids []string) {
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	defer cancel()
	var found atomic.Bool
	errs := parallel(ctx, len(ids), func(i int) error {
		if found.Load() {
			return nil
		}
		items, err := d.s.readMany(ctx, "locations", ids[i], "devices", decodeDevice, 1)
		switch {
		case err == nil && len(items) > 0:
			found.Store(true)
		case err != nil && !errors.Is(err, ErrNotAvailable):
			return err
		}
		return nil
	})
	verdict := verdictUnusable
	switch {
	case found.Load():
		verdict = verdictUsable
	case anyError(errs):
		verdict = verdictUndecided
	default:
		// Without any device, every empty list is correct.
		devices := d.s.devices.Snapshot(ctx, false)
		switch {
		case devices.Complete && len(devices.Items) == 0:
			verdict = verdictUsable
		case len(devices.Items) == 0:
			verdict = verdictUndecided
		}
	}

	d.mu.Lock()
	if d.key == key && d.verdict != verdictUsable {
		d.verdict, d.at = verdict, d.s.locations.now()
	}
	d.cur = nil
	d.mu.Unlock()
	close(done)
}

func anyError(errs []error) bool {
	for _, err := range errs {
		if err != nil {
			return true
		}
	}
	return false
}
