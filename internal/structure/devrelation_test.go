// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

// A probe that belongs to the previous location list says nothing about the
// new one: the page has to ask again instead of showing a final answer.
func TestProbeOfAnOlderLocationListIsNoAnswer(t *testing.T) {
	s, _ := newService(t, gatewaytest.New(t, gatewaytest.WithRelations()))
	s.Locations(ctx(t), false)

	old := make(chan struct{})
	s.devRel.mu.Lock()
	s.devRel.key, s.devRel.cur = time.Unix(1, 0), old
	s.devRel.mu.Unlock()
	go func() {
		time.Sleep(50 * time.Millisecond)
		s.devRel.mu.Lock()
		s.devRel.cur = nil
		s.devRel.mu.Unlock()
		close(old)
	}()

	got, err := s.LocationDevices(ctx(t), hausID)
	if err != nil || got.Reliable || !got.Checking {
		t.Errorf("while the list changed = %+v, err = %v, want checking", got, err)
	}
	got, err = s.LocationDevices(ctx(t), hausID)
	if err != nil || !got.Reliable || got.Checking {
		t.Errorf("asked again = %+v, err = %v, want reliable", got, err)
	}
}
