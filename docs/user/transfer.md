# Export and import

**Transfer** in the UI (`GET /api/export`, `POST /api/import`) moves streets with their house numbers and geo objects between instances as one JSON document keyed by natural keys.

Both can be limited to manual rows, to the rows of some collectors, or both. An export includes the rows a selected row needs, such as a house number's street.

On import, rows are matched to stored ones by their keys: streets by name, district, city and country; house numbers by number and addition on their street; geo objects by `externalId` if they have one, else by group and name. Unmatched rows are created as manual rows. A matched row that differs is kept as it is (mode `skip`, the default) or overwritten (mode `update`), unless a collector owns it: those are never changed. An import is one transaction, and a dry run shows what it would do.
