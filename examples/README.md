# Example templates

A complete `posta-tpl` folder: three templates and one shared stylesheet.

| Folder | Shows |
|---|---|
| `account-welcome/` | HTML and text in two languages (`en`, `fr`), a stylesheet, sample data |
| `password-changed/` | Text-only template: the subject is in the `.txt` front matter |
| `order-shipped/` | A list rendered with `{{range items}}…{{end}}`, and a quoted subject (quotes are required when it starts with `{{`) |
| `stylesheets/brand.css` | Stylesheet `brand`, shared by two templates |

Try it against your workspace:

```sh
cp -r examples my-templates && cd my-templates
export POSTA_API_KEY=...        # a workspace API key with write scope
posta-tpl validate
posta-tpl plan                  # three templates and one stylesheet to create
posta-tpl push
```

The names don't clash with the templates Posta seeds into new workspaces, so pushing them adds templates and changes nothing else.
