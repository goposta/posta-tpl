# posta-tpl

Keep your Posta email templates in a folder, in git, and sync them with a Posta workspace.

## Install

Download the archive for your platform from the
[releases page](https://github.com/goposta/posta-tpl/releases), unpack it and put `posta-tpl`
on your `PATH`. Builds are available for Linux, macOS and Windows on amd64 and arm64, and
`checksums.txt` lists the SHA-256 of each archive.

Or build from source with Go:

```sh
go install github.com/goposta/posta-tpl@latest
```

## Quick start

```sh
posta-tpl init --url https://posta.example.com   # writes posta.yaml
export POSTA_API_KEY=...                          # a workspace API key with write scope
posta-tpl pull                                    # fetch the workspace's templates
# edit files, then:
posta-tpl plan                                    # what would change
posta-tpl push                                    # apply it
```

[examples/](examples/) is a complete folder with three templates and a shared stylesheet,
ready to validate and push. Each release archive includes it.

## Folder layout

```
templates/
  posta.yaml
  stylesheets/
    brand.css               # stylesheet "brand"
  welcome-email/            # template "welcome-email": the folder name is the template name
    template.yaml           # optional metadata
    sample.json             # optional sample data for previews
    en.html                 # one file pair per language
    en.txt
    fr.html
    pt-BR.html
```

The subject goes in front matter at the top of the language's `.html` file, or of its `.txt`
file when there is no HTML version:

```html
---
subject: Welcome, {{name}}
---
<p>Hello {{name}}</p>
```

Quote the subject if it starts with `{{`: `subject: "{{name}}, welcome"`.

`template.yaml`, all fields optional:

```yaml
display_name: Welcome email
description: Sent after sign-up
default_language: en
stylesheet: brand
```

Template and stylesheet names are lowercase letters, digits and hyphens. `partials/` and `layouts/`
are reserved folder names.

## How push works

- Templates and stylesheets are matched by name.
- A new template is created in a single request, with all its languages.
- When an existing template's content differs from its **active version**, push creates a new
  version, adds every language and activates it. Versions are never edited in place, so earlier
  versions stay available for rollback in the dashboard.
- `push --draft` creates the version without activating it. A later `push` activates that draft
  if it still matches the folder, rather than creating another version.
- Display name, description, default language and sample data are updated in place and don't
  create a new version.
- A language missing from the folder is missing from the new version.
- Changing a stylesheet changes every template version that uses it.
- Templates that are only on the server are listed and left alone.
- Templates last edited in the dashboard's visual builder are blocked: pushing HTML would detach
  them from the builder. `--force` pushes them anyway.

## Commands

| Command | |
|---|---|
| `init [--url URL] [--workspace ID]` | Write `posta.yaml` |
| `validate` | Check the folder offline |
| `plan [name...] [--exit-code]` | Show changes; `--exit-code` exits 2 when there are any, for CI |
| `push [name...] [--draft] [--force]` | Apply changes |
| `pull [name...] [--force]` | Write server templates into the folder; folders with local changes are skipped unless `--force` |

Common flags: `-C DIR` sets the template folder, `-p NAME` picks a profile.

## Configuration

```yaml
default_profile: staging
profiles:
  staging:
    url: https://posta.staging.example.com
    api_key_env: POSTA_STAGING_KEY
  prod:
    url: https://posta.example.com
    workspace: "3"            # only needed for account-wide keys
    api_key_env: POSTA_PROD_KEY
```

Environment variables override the file: `POSTA_PROFILE`, `POSTA_URL`, `POSTA_WORKSPACE_ID`,
and `POSTA_API_KEY` (or the variable named by `api_key_env`).

## CI

```yaml
- run: posta-tpl plan -C templates --exit-code   # on pull requests: fails when templates are out of sync
- run: posta-tpl push -C templates -p prod       # on main
```

## License

Apache-2.0
