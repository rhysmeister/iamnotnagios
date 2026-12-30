# IANN – notes for contributors

IANN (I Am Not Nagios) is a Go monitoring system. See README.md for the layout.

## Keep the documentation up to date

The in-app documentation (**Documentation** in the sidebar, route `#/docs`) lives in
`internal/web/static/docs.js`. It describes how IANN *actually* behaves, using
hand-written SVG diagrams. It must evolve with the product:

- **Any change to user-visible behaviour updates the docs in the same change.** That
  includes config fields, defaults, builtins and their args, macros, run_on rules, the
  SOFT/HARD state logic, connections (ssh, docker, kubectl, winrm), SSH and host-key
  handling, notification matching and roll-ups,
  roles and permissions, single sign-on (OIDC), API tokens and the configuration API, error kinds and hints, CLI commands and flags, webhook types and
  their payloads, and themes and theme variables.
- Update the matching **diagram** as well as the prose and tables. A stale diagram is worse
  than none.
- Bump `DOCS_UPDATED` at the top of `docs.js`.
- Keep `README.md`, the commented starter config in `internal/scaffold/files/` and
  `docs.js` consistent with each other.
- Examples in the docs must work. `internal/config/docs_example_test.go` checks the
  macro example, `internal/config/theme_test.go` the custom theme and
  `internal/notify/webhook_test.go` the webhook YAML and PagerDuty body (both read the
  example straight out of `docs.js`), `internal/register/docs_example_test.go` the
  host wizard's `data/hosts.yaml` (SSH and other connections) and `internal/objects/docs_example_test.go` the UI's
  `data/objects.yaml`, `internal/config/auth_test.go` the single sign-on config, `internal/config/connections_test.go` the Connections example and
  `internal/objects/ansible_test.go` the API's curl and Ansible examples. Add a test when you add an example that could silently go wrong.
- New feature without a home in the docs? Add a section to the `sections` array.
- The Ansible collection (`ansible/ansible_collections/iann/iann`) has one module per kind,
  **generated** from the config types and the configuration reference tables in `docs.js`.
  After changing a config field or its reference row, run `make ansible-modules`;
  `go test ./internal/objects` fails when a module is stale or a field has no reference row.
  A new kind or section also goes in `objects.Kinds`/`objects.Sections` (the API) and in the
  choices of the hand-written `settings`, `config_object` and `config_info` modules (a test checks).
  The hand-written `user` module drives `/api/users`; a change to that API updates it and the
  user tasks in `test/ansible`.

Diagram helpers (`box`, `node`, `arrow`, `line`, `label`, `group`, `dot`) are at the top
of `docs.js` and use theme CSS variables (`.d-*` classes in `app.css`), so diagrams follow
the active theme. Never hard-code a colour in `app.css`, `app.js`, `k8s.js` or `docs.js`: use a
theme variable (`var(--accent)`, `var(--crit)`, …) or `color-mix()` on one. A new variable
gets a derived default in `app.css`; a new built-in theme goes in `internal/themes/themes.css`
and must set every variable in `themes.BaseVars` (a test checks).

To preview without logging in, load `app.css`, `internal/themes/themes.css`, `theme.js` and
`docs.js` into a blank page, set `data-theme` on `<html>`, and render
`window.IANN_DOCS.sections`.

## Checks before finishing

```bash
gofmt -l . && go vet ./... && go test ./...
iann init /tmp/x && iann validate -c /tmp/x/iann.yaml   # starter config must stay valid
```

When you change the configuration API, the token handling or the collection, run
`make ansible-test` (ansible-test sanity, then playbooks against a real IANN).

When you change a host builtin, a profile, SSH execution or the connection layer
(`internal/conn`), also run the end-to-end lab
against real VMs: `make e2e` (or `IANN_E2E_HOSTS=ubuntu make e2e` for a quick pass). It
needs Vagrant; see `test/e2e/README.md`. Add a fault to `test/e2e/e2e_test.go` when you
add a check that can fail in a way the lab can reproduce. The docker connection runs live in
the Docker lab (`test/lab`: hosts `web01-docker`, `db01-docker`). WinRM has unit tests only
(MS-NLMP test vectors and a fake WinRM service): no lab has a Windows host.
