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
import type { HouseNumber } from '../../api/types';
import { formatCoordinates, formatHouseNumber, osmUrl } from '../../lib/format';
import './HouseNumbersTable.scss';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function HouseNumbersTable({
  houseNumbers,
  loading,
  onCreate,
  onEdit,
  onDelete,
}: {
  /** Already in street order. */
  houseNumbers: HouseNumber[];
  loading: boolean;
  onCreate: () => void;
  onEdit: (h: HouseNumber) => void;
  onDelete: (h: HouseNumber) => void;
}) {
  return (
    <Paper className="house-numbers-table">
      <div className="house-numbers-table__header">
        <Typography variant="h6" component="h2">
          {houseNumbers.length === 1
            ? `${houseNumbers.length} house number`
            : `${houseNumbers.length} house numbers`}
        </Typography>
        <Button variant="contained" startIcon={<SymbolIcon name="add" />} onClick={onCreate}>
          Add house number
        </Button>
      </div>
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Number</TableCell>
              <TableCell>Postcode</TableCell>
              <TableCell>Coordinates</TableCell>
              <TableCell align="right">Actions</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {houseNumbers.map((h) => (
              <TableRow key={h.id} hover>
                <TableCell>{formatHouseNumber(h)}</TableCell>
                <TableCell>{h.postcode}</TableCell>
                <TableCell className="house-numbers-table__coordinates">
                  <Link
                    href={osmUrl(h.latitude, h.longitude)}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    {formatCoordinates(h.latitude, h.longitude)}
                  </Link>
                </TableCell>
                <TableCell align="right">
                  <RowActions
                    collectorId={h.collectorId}
                    onEdit={() => onEdit(h)}
                    onDelete={() => onDelete(h)}
                  />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      {!loading && houseNumbers.length === 0 && (
        <Typography variant="body2" color="text.secondary" className="house-numbers-table__empty">
          This street has no house numbers yet.
        </Typography>
      )}
    </Paper>
  );
}
