# Collectors

Collectors are executables in `COLLECTORS_DIR` that fetch addresses (and optionally geo objects) from a source, such as open data, OpenStreetMap or another tmd-address, and print them as JSON. The server syncs their output into the database. Ready-made collectors are in [address-collectors](https://github.com/Nils-witt/address-collectors); how to write one is in [the collector contract](../collectors/contract.md).

Only members of `ADMIN_GROUP` manage collectors, on the **Collectors** page of the UI (`/api/collectors`).

## Adding a collector

Copy the executable into `COLLECTORS_DIR` (in the image, a static binary mounted at `/collectors`), then reload the list. A reload runs `describe` on each executable. Collectors that are gone are marked missing; their settings and rows are kept.

## Settings

Each collector declares its settings (with a schema) in `describe`. **Settings** edits them; values are validated against that schema. Secrets keep their value when they are not sent again. A collector that lacks a required setting doesn't run.

## Running

- **Run now** starts a run; **Cancel run** stops it. A run is killed after `COLLECTOR_TIMEOUT`.
- **Schedule** sets a cron expression: five fields (minute, hour, day of month, month, day of week), descriptors such as `@daily` or `@every 6h` (at least `@every 1m`), and an optional `CRON_TZ=<IANA zone>` prefix, e.g. `CRON_TZ=Europe/Berlin 0 3 * * *`. Without the prefix, times are in the server's time zone (`TZ`). A due run starts within about 15 seconds, on one instance only. It is skipped, not retried, while the collector is still running, is missing or invalid, or lacks required settings.
- **Runs** lists past runs with their logs, live while one runs. `COLLECTOR_RUN_HISTORY` runs are kept per collector.

## Hiding addresses

**Hide addresses** leaves everything a collector owns out of address search, reverse geocoding and the suggestions, for everyone and at the [read-only caches](../operations/caches.md) too. Nothing is deleted: runs keep the rows current, and **Show addresses** brings them back at once.

- A street of the collector stays visible while it has a house number or geo object that is not hidden.
- Hidden rows still belong to the collector. Another collector that returns the same streets still gets conflicts for them, so hiding one source does not let another take its place: delete the collector with its data for that.
- A visible geo object keeps its address, even at a hidden house number.
- The **Streets**, **House numbers** and **Geo objects** pages, the matching list routes of the API and the export still hold hidden rows.
- Deleting a hidden collector without its data turns its rows into manual ones, which are visible again.

## What a run changes

Rows a collector returns belong to it: later runs update them, and rows it no longer returns are deleted. Rows a collector owns are read-only in the API and the UI. Geo objects without an address are attached to the nearest house number within `COLLECTOR_GEO_MAX_DISTANCE_M`. The details are in [the collector contract](../collectors/contract.md#what-tmd-address-does-with-the-output).
