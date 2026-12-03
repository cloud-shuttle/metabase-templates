# mbstemplate

Go tool that templates Metabase dashboards. It exports a dashboard to JSON, rewrites it for another database, and creates the dashboard through the Metabase API.

A template keeps the question, layout, filters, and charts, and replaces instance-specific ids with placeholders:

- `{{database}}`
- `{{table:reporting_orders}}`
- `{{field:reporting_orders.order_status}}`

`apply` binds those placeholders to the target database's current field ids. `bake` does the same against a schema file so you can see unresolved columns before anything is created.

## Install

```bash
go build -o mbstemplate ./cmd/mbtemplate
```

The same binary talks to Metabase Cloud and to a self-hosted open-source instance. Set the URL yourself. Nothing is sent to a host you did not name.

```bash
# Self-hosted open source, usually http://localhost:3000
export METABASE_URL=http://localhost:3000
export METABASE_USERNAME=you@example.com
export METABASE_PASSWORD=...

# Or an API key, on Cloud and on open source since 0.47
export METABASE_API_KEY=mb_...

mbtemplate export --dashboards 1,2 --database "Sample Database" --collection "Our analytics"
mbtemplate apply --templates templates/new --database "Sample Database" --collection "Our analytics"
```

A password is exchanged for a session at `POST /api/session`. An API key is sent as `x-api-key`. Either one is enough.

## Commands

```bash
# Pull live dashboards into templates/new/<id>_<name>/{dashboard.json,cards/}
mbtemplate export --dashboards 1,2 --database "Sample Database"

# Copy them onto another database. A second apply updates the same dashboard.
mbtemplate apply --templates templates/new --database "Warehouse" --collection "Published"

# Show what that apply would change. --replace archives the previous dashboard of the same name.
mbtemplate diff --templates templates/new --database "Warehouse" --collection "Published"

# Start a one-card dashboard for an empty instance.
mbtemplate init --table orders --collection Analytics --out templates/new/orders

# Export or apply group and collection grants. This file is not part of a dashboard.
mbtemplate access export --out access.yaml
mbtemplate access apply --file access.yaml

# Rename tables and columns with the built-in example map, or pass your own JSON file.
mbtemplate apply --templates templates/example --database "Warehouse" --collection "Published" --profile marts

# Resolve offline. Exits non-zero when any card cannot be bound.
mbtemplate bake --templates templates/new --schema schema.json --database-id 36

# Run every tile in the target collection
mbtemplate check --database "Warehouse" --collection "Published" --report health_report.json
```

A named `--target` from `mbtemplate.json` ignores a conflicting `--database` or `--collection`. Pass `--database` and `--collection` when you do not have a named target.

Dashboard cards are saved with the endpoint that instance understands. Current open source (0.48 and later) takes `PUT /api/dashboard/:id`. Metabase 0.47 takes `PUT /api/dashboard/:id/cards`. Older open source adds cards one at a time with `POST /api/dashboard/:id/cards`. Questions saved by an older Metabase use `["field-id", …]` as well as the current field clause, and both are templated.

Export keeps a pinned dashboard's `collection_position`. Apply sends that position, which is how Metabase pins an item in its collection. `apply --pin` pins a dashboard that has no saved position and places it first. Apply does not unpin a dashboard.

The first apply writes `applied.json` beside the template and then runs the new dashboard's tiles. A later apply updates those same cards and that same dashboard. If someone edited a card or a dashboard filter in Metabase after that, apply stops instead of overwriting the edit. `--force` overwrites it. `--replace` archives an older dashboard of the same name after the update succeeds. A failed first create archives only the dashboard that run created. A tile that fails to execute leaves `applied.json` in place and makes the command exit non-zero. `access export` and `access apply` read and write `access.yaml`, which holds group, collection, and database grants and is not part of a dashboard template. `people`, `databases`, `embedding`, and `subscriptions` are separate commands for the same reason. Passwords and the embedding secret come from environment variables and are never written to those files.

## Profiles

| Profile | What it does |
|---|---|
| `identity` (default) | Keeps every column name. This is the right profile for copying a dashboard onto another database, including a self-hosted one |
| `marts` | Renames tables and columns with the small example map embedded in the binary, and rewrites those names in native SQL and chart settings |
| `maps.json` | Your own rename file with `tables`, `fields`, `table_fields`, `exempt_tables`, `parameters`, `parameter_labels`, and `native_columns`. Placeholder binding uses it. Native SQL and chart rewrites run for the built-in `marts` profile |

One parameter mapping that points at a missing column is dropped. The other filters on that tile stay. A card whose query itself cannot be bound is skipped and reported.

Native SQL table names are replaced on word boundaries. `reporting_orders` does not rewrite `reporting_orders_archive`.

## Template layout

```
templates/example/1_Orders/
  dashboard.json          # name, parameters, tabs, dashcard positions
  cards/10_Orders.json
templates/deps/1.json     # source-card models that are not on the grid
templates/old/...         # optional previous export, used to recover tab ids
```

`apply` reads this layout.

## Schema file

`bake --schema` reads:

```json
{
  "mart_orders": {
    "id": 10,
    "fields": ["status", "account_name"]
  }
}
```

`fields` may instead be an object of column name to Metabase field id. Regenerate this file from the target database before treating a bake as proof that the templates resolve. A schema captured from another database will fail every lookup that names a table it does not have.

## Configuration

Copy `mbtemplate.example.json` to `mbtemplate.json` to add targets. There are no built-in hosts or databases.

| Variable | Purpose |
|---|---|
| `METABASE_URL` | Instance URL, for example `http://localhost:3000` |
| `METABASE_API_KEY` | API key. Works on Cloud and on open source since 0.47 |
| `METABASE_SESSION` | Session token, if you already have one |
| `METABASE_USERNAME` and `METABASE_PASSWORD` | Used when no key or session is set. `METABASE_USER` is accepted as the username |
| `METABASE_TARGET` | A target name from `mbtemplate.json` |
