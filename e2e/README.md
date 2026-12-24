# Browser tests (Playwright)

Playwright tests of the viewer. `playwright.config.js` starts:

- the viewer with `go run` on `127.0.0.1:4183` (`TZ=Europe/Vienna`), project `chromium`;
- a second viewer with `BASE_PATH=/knx` on `4185`, behind `base-path-proxy.js` on
  `4186` (a reverse proxy that keeps the path and sends misleading
  `X-Forwarded-*` headers), project `base-path`;
- `mock-oidc.js`, a mock OIDC provider that emulates the Keycloak endpoints of a
  realm (not a real Keycloak) on `4184` (users `alice` with the role
  `knx-viewer` and `bob` without it, password `test-password`), and a third
  viewer on `4187` with sign-in enabled against it, project `auth`;
- `mock-gateway.js`, a mock semantic-knx-gateway (token, health, statistics, 130
  datapoints, history events with ranges and paging, value changes over a
  WebSocket) on
  `4188` whose events are dated relative to now, and a fourth viewer on `4189`
  in front of it (`POLL_INTERVAL=5s`, `METRICS_CACHE_TTL=5s`), project
  `gateway`. `POST /test/scenario` with `{"fail": ["/api/v2/stats"]}` switches
  endpoints to errors, `POST /test/reset` restores it. For the Live page,
  `POST /test/emit` with `{"id": "dp-120", "value": "21.5"}` sends a value change,
  `POST /test/ws-close` with `{"code": 4401}` closes the connections, the scenario
  `{"refuseWs": 403}` refuses new ones and `GET /test/ws` counts them;
- a fifth viewer on `4190` with sign-in, `SESSION_IDLE_TIMEOUT=1m` and the mock
  gateway, project `auth-idle` (`idle.spec.js`, takes about 3 minutes): reloads on
  the timer and an open Live page do not keep the session alive, Retry does;
- further projects on the same servers: `contrast` (WCAG 2.2 AA contrast of text,
  control borders and focus rings, both themes, also on the sign-in viewer),
  `load` (five parallel sessions against `gateway`; gateway requests per cache
  period and response times, K15; one gateway connection for the Live page, K20), `webkit-ipad-portrait` and
  `webkit-ipad-landscape` (the overview, datapoints, history and Live flows in WebKit,
  touch), and the `visual-*` projects below. Keyboard operation and visible
  focus are in `keyboard.spec.js` (project `gateway`); the base path with data in
  `base-path.spec.js`.

The projects `chromium` and `base-path` run without sign-in. `chromium` needs no
gateway; `base-path` has one (the viewer on `4185` uses the mock gateway) for the
data flow below the prefix.

## Visual snapshots

`visual.spec.js` compares every page in both themes with reference images
(overview, service, datapoints, detail with history, rejected range, menu, sign-in,
access denied, "not available") at desktop 1920×1080, laptop 1366×768, iPad
landscape 1180×820 and portrait 820×1180 (Chromium and WebKit) and phone 375×812
(projects `visual-*`). `shot()` resizes the viewport to the height of the page, so
the images are as wide as the project and as tall as the page, not as the heights
above (the fixed status bar then sits below the content). Times, the version and
charts, whose content depends on the time of day, are hidden by `visual.css`;
texts with a date or age that are no `<time>` element are masked in `shot()`.

The comparison of a page allows 100 different pixels (`pageDiffPixels`), an absolute
number, so it does not grow with the height of the page. The shell that every page
shares is compared separately with a limit of 30 pixels (`shellDiffPixels`): the
top bar (`shell-topbar-*`), on the phone the header and the open drawer
(`shell-header-*`, `shell-drawer-*`), and the status bar (`shell-status-*`), one page
per theme and size. A removed or changed link is several hundred pixels there. The
time zone of the status bar is masked, because its UTC offset changes with daylight
saving time. If a run on an unchanged commit is not stable, raise the limit with a
reason instead of masking more.

Images differ between operating systems, so they are only taken and compared in
the Playwright container of CI (`E2E_VISUAL_CONTAINER=1`); without it the tests
are skipped. The images are in `visual.spec.js-snapshots/` and committed; the
names are `<name>-<project>-linux.png`, e.g.
`overview-light-visual-ipad-portrait-webkit-linux.png`. `test.yml` compares them
and fails when they are missing. A change to the look of a page needs new images
in the same pull request.

### Create or update the baselines

Do it after a **deliberate** change of the look (templates, `app.css`, a new page
or screenshot in `visual.spec.js`) and after a new Playwright version (then write
all images again, and keep the container tag in the workflows, in `Dockerfile` and
`package.json` in step). Changes to `visual.css` that affect the rendered output also require new images.

**With the workflow (no Docker needed).** On GitHub: *Actions*, `Visual baselines`,
*Run workflow*, branch of the change (or push a branch `test/visual-baselines*`).
It writes the images in the same container as `test.yml`, uploads them as the
artifact `visual-baselines` and commits them to that branch. Pull the branch,
then review the images (below). In a pull request the test run for this commit
waits for an approval; approve it there or push another commit.

**With Docker on your machine.** Requirements: Docker and a checkout of the branch
whose look the images should show.

```bash
# once, and after changes to Dockerfile or package-lock.json (repository root)
docker build -t knx-viewer-e2e -f e2e/Dockerfile e2e

# write all images, also those that differ by less than the tolerance of the
# comparison (only some pages: append e.g. -g "overview")
docker run --rm --ipc=host --user "$(id -u):$(id -g)" -v "$PWD":/work knx-viewer-e2e --update-snapshots=all

# check that they are stable: this comparison must pass when run again
docker run --rm --ipc=host --user "$(id -u):$(id -g)" -v "$PWD":/work knx-viewer-e2e
```

On Windows run the same in Git Bash or WSL (the `-v "$PWD":/work` form); in
PowerShell use `-v "${PWD}:/work"` and leave out `--user`.

`--user` makes the files the container writes (`e2e/node_modules/`,
`e2e/visual.spec.js-snapshots/`, `e2e/test-results/`) belong to you instead of
`root`; if they belong to `root` anyway, take them back with
`sudo chown -R "$(id -u):$(id -g)" e2e`.

**Review every new or changed image** before committing: both themes, nothing
cut off, the status bar below the content, no "Not available" notices (except in
the `overview-failed` images), no placeholder in the status bar. Then commit only
the images and open a pull request:

```bash
git add e2e/visual.spec.js-snapshots
git commit -m "test: update visual baselines"
```

### Compare

On a difference the test fails and writes, per screenshot, the expected and the
actual image and a diff image (`*-expected.png`, `*-actual.png`, `*-diff.png`) and a
trace to `e2e/test-results/` (the artifact `viewer-playwright-report` in CI). If
the change is intended, write new images as above, otherwise fix the layout.
`test-results/` is not committed.

Without `E2E_VISUAL_CONTAINER=1` (on your machine without the container) the
visual projects skip their tests.

The other projects:

```bash
cd e2e
npx playwright install chromium webkit   # once
npx playwright test --project=contrast
npx playwright test --project=load       # about 2 minutes
```

## Load test

`load.spec.js` opens five sessions (overview, service, list, detail and detail
with 7 days) for 17 s and checks that the gateway gets at most one request per
cache period and path (`/test/requests` of the mock gateway) and that 95 % of
the fragments answer within one second. Two paths are allowed more on purpose:
the single datapoint read of the detail page is not cached (one request per open
page and poll), and the history of the two ranges are two cache entries.

A second test opens the Live page in five sessions: the gateway sees one
WebSocket with every datapoint subscribed once, every session gets every event,
and the connection closes 30 seconds after the last page has gone.

```bash
cd e2e
npm ci
npx playwright install chromium   # once, or set E2E_CHROMIUM_PATH
npm run test:e2e
```

CI runs the tests in the `mcr.microsoft.com/playwright:v1.66.1-noble`
container; keep that tag and the `@playwright/test` version in `package.json`
in step. The report is uploaded as the `viewer-playwright-report` artifact.

In CI a WebKit test that ends in the test timeout is repeated once, because
`page.goto` has hung there with Playwright 1.56.1. Other failures, such as a
changed image, are not repeated. A test that passes the second time is listed as "flaky" at the
end of the log and does not fail the run; look at its trace when it happens again.
Chromium tests are not repeated.
