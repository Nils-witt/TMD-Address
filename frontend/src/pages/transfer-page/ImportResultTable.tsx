import { Table, TableBody, TableCell, TableHead, TableRow, Typography } from '@mui/material';
import type { ImportEntityStats, ImportResult } from '../../api/types';

const COLUMNS: (keyof ImportEntityStats)[] = ['created', 'updated', 'unchanged', 'skipped'];

const COLUMN_LABELS: Record<keyof ImportEntityStats, string> = {
  created: 'Created',
  updated: 'Updated',
  unchanged: 'Unchanged',
  skipped: 'Skipped',
};

/** What an import did, or would do, per kind of row. */
export default function ImportResultTable({ result }: { result: ImportResult }) {
  const rows: { label: string; stats: ImportEntityStats }[] = [
    { label: 'Streets', stats: result.streets },
    { label: 'House numbers', stats: result.houseNumbers },
    { label: 'Geo objects', stats: result.geoObjects },
  ];

  return (
    <div>
      <Typography variant="subtitle1" component="h2">
        {result.dryRun ? 'Preview: nothing was changed' : 'Imported'}
      </Typography>
      <Table size="small">
        <TableHead>
          <TableRow>
            <TableCell />
            {COLUMNS.map((column) => (
              <TableCell key={column} align="right">
                {COLUMN_LABELS[column]}
              </TableCell>
            ))}
          </TableRow>
        </TableHead>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={row.label}>
              <TableCell component="th" scope="row">
                {row.label}
              </TableCell>
              {COLUMNS.map((column) => (
                <TableCell key={column} align="right">
                  {row.stats[column]}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <Typography variant="body2" color="text.secondary">
        Skipped rows differ from the file but were kept, because a collector owns them or because
        stored rows are kept as they are.
      </Typography>
    </div>
  );
}
