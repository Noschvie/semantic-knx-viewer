# SPDX-FileCopyrightText: 2026 Noschvie
# SPDX-License-Identifier: AGPL-3.0-or-later

# The environment of the visual tests on your own machine: the Playwright
# container of CI (same tag as in .github/workflows/*.yml and the same version
# as @playwright/test in package.json) plus Go, which starts the viewer.
# Build and run from the repository root (see README.md, "Visual snapshots"):
#   docker build -t knx-viewer-e2e -f e2e/Dockerfile e2e
#   docker run --rm --ipc=host --user "$(id -u):$(id -g)" -v "$PWD":/work knx-viewer-e2e
# Append --update-snapshots=all to write the baselines into
# e2e/visual.spec.js-snapshots/.
FROM golang:1.26-bookworm AS go
FROM mcr.microsoft.com/playwright:v1.56.1-noble

COPY --from=go /usr/local/go /usr/local/go

# HOME in /tmp: with --user the host's UID has no home in the image, and npm,
# Go (module and build cache) and the browsers write there.
ENV PATH="/usr/local/go/bin:${PATH}" \
    E2E_VISUAL_CONTAINER=1 \
    HOME=/tmp

# The repository is mounted at /work. Arguments of "docker run" go to Playwright.
WORKDIR /work
ENTRYPOINT ["sh", "-c", "cd e2e && npm ci --no-audit --no-fund && npx playwright test visual.spec.js --project='visual-*' \"$@\"", "--"]
