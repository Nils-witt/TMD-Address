import {
  Button,
  Link,
  Paper,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';
import RowActions from '../../components/RowActions';
import type { GeoObject, HouseNumber } from '../../api/types';
import { formatCoordinates, formatHouseNumber, osmUrl } from '../../lib/format';
import './GeoObjectsTable.scss';
import SymbolIcon from '@/components/symbols/SymbolIcon';

/** The geo objects on one street. */
export default function GeoObjectsTable({
  geoObjects,
  houseNumbersById,
  loading,
  onCreate,
  onEdit,
  onDelete,
}: {
  /** Already in display order. */
  geoObjects: GeoObject[];
  /** The street's house numbers, to label the geo objects at them. */
  houseNumbersById: Map<string, HouseNumber>;
  loading: boolean;
  onCreate: () => void;
  onEdit: (g: GeoObject) => void;
  onDelete: (g: GeoObject) => void;
}) {
  return (
    <Paper className="geo-objects-table">
      <div className="geo-objects-table__header">
        <Typography variant="h6" component="h2">
          {geoObjects.length === 1
            ? `${geoObjects.length} geo object`
            : `${geoObjects.length} geo objects`}
        </Typography>
        <Button variant="contained" startIcon={<SymbolIcon name="add" />} onClick={onCreate}>
          Add geo object
        </Button>
      </div>
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Name</TableCell>
              <TableCell>Group</TableCell>
              <TableCell>House number</TableCell>
              <TableCell>Coordinates</TableCell>
              <TableCell align="right">Actions</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {geoObjects.map((g) => {
              const houseNumber = g.houseNumberId
                ? houseNumbersById.get(g.houseNumberId)
                : undefined;
              return (
                <TableRow key={g.id} hover>
                  <TableCell>{g.name}</TableCell>
                  <TableCell>{g.group}</TableCell>
                  <TableCell>{houseNumber ? formatHouseNumber(houseNumber) : ''}</TableCell>
                  <TableCell className="geo-objects-table__coordinates">
                    <Link
                      href={osmUrl(g.latitude, g.longitude)}
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      {formatCoordinates(g.latitude, g.longitude)}
                    </Link>
                  </TableCell>
                  <TableCell align="right">
                    <RowActions
                      collectorId={g.collectorId}
                      onEdit={() => onEdit(g)}
                      onDelete={() => onDelete(g)}
                    />
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </TableContainer>
      {!loading && geoObjects.length === 0 && (
        <Typography variant="body2" color="text.secondary" className="geo-objects-table__empty">
          This street has no geo objects yet.
        </Typography>
      )}
    </Paper>
  );
}
