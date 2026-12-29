# Web UI

The admin UI is served at `/ui/` and signs in at the OpenID Connect provider.

| Page | What |
|---|---|
| **Streets** | Streets with their city and district; open one for its house numbers |
| **House numbers** | Every house number with its coordinates |
| **Geo objects** | Named points such as hydrants or hospitals, grouped by `group` |
| **Import & export** | Export and import ([Export and import](transfer.md)), and deleting manual or collected data ([Deleting data](transfer.md#deleting-data)) |
| **API tokens** | Your API tokens ([API and tokens](api.md)) |
| **Collectors** | Members of `ADMIN_GROUP` only ([Collectors](../runtime/README.md)) |

Rows a collector owns are read-only: the collector's next run would overwrite a change.

## Data

- A **street** has a name, district, city and country, which together are unique.
- A **house number** belongs to a street, with a number, an optional addition and coordinates.
- A **geo object** has a group, a name, coordinates, optionally an address and an `externalId`. The tile server pushes the geo objects of its maps with address sync here, with `externalId`s of the form `tileserve:<server>:<map>:<object>`.
