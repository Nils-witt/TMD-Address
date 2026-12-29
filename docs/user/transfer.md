# Export and import

**Import & export** in the UI (`GET /api/export`, `POST /api/import`) moves streets with their house numbers and geo objects between instances as one JSON document keyed by natural keys.

Both can be limited to manual rows, to the rows of some collectors, or both. An export includes the rows a selected row needs, such as a house number's street.

On import, rows are matched to stored ones by their keys: streets by name, district, city and country; house numbers by number and addition on their street; geo objects by `externalId` if they have one, else by group and name. Unmatched rows are created as manual rows. A matched row that differs is kept as it is (mode `skip`, the default) or overwritten (mode `update`), unless a collector owns it: those are never changed. An import is one transaction, and a dry run shows what it would do.

## Deleting data

**Delete data** on the same page (`DELETE /api/data`) deletes manual rows (`manual=true`), the rows of some collectors (`collector=<id>`, repeatable), or both. It is one transaction; the UI shows what will go before it deletes anything (`dryRun=true` in the API).

- Anyone with full access may delete manual rows. Deleting a collector's rows takes a member of `ADMIN_GROUP`, and no API token.
- A row that others depend on, which were not chosen, is kept with its owner: the street of a remaining house number or geo object, and the house number a remaining geo object is at.
- The collector stays, and its next run adds its rows again. Remove its schedule first if they should stay away, or [hide them](../runtime/README.md#hiding-addresses) instead. While it runs, its rows can't be deleted (409).
