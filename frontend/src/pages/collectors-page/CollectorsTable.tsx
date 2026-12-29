import {
  Button,
  Chip,
  IconButton,
  Paper,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from '@mui/material';
import type { Collector } from '../../api/types';
import {
  collectorStatusColor,
  collectorStatusLabel,
  runStatusColor,
  runStatusLabel,
  summary,
} from '../../features/collectors/collectorFormat';
import { formatDateTime } from '../../lib/format';
import { localized } from '../../lib/localized';
import './CollectorsTable.scss';
import SymbolIcon from '@/components/symbols/SymbolIcon';

function LastRun({ collector }: { collector: Collector }) {
  const run = collector.lastRun;
  if (!run) return <>Never run</>;

  return (
    <div className="collectors-table__last-run">
      <Chip size="small" color={runStatusColor[run.status]} label={runStatusLabel[run.status]} />
      <Typography variant="caption" color="text.secondary">
        {formatDateTime(run.finishedAt ?? run.startedAt)}
        {run.stats && ` · ${summary(run.stats)}`}
      </Typography>
    </div>
  );
}

function Schedule({ collector }: { collector: Collector }) {
  if (!collector.schedule) {
    return (
      <Typography variant="body2" color="text.secondary">
        Manual only
      </Typography>
    );
  }

  return (
    <div>
      <Typography variant="body2" className="collectors-table__schedule">
        {collector.schedule}
      </Typography>
      {collector.nextRunAt && collector.status === 'ok' && (
        <Typography variant="caption" color="text.secondary" component="div">
          {`next ${formatDateTime(collector.nextRunAt)}`}
        </Typography>
      )}
    </div>
  );
}

export default function CollectorsTable({
  collectors,
  loading,
  reloading,
  onReload,
  onRun,
  onCancel,
  onSettings,
  onSchedule,
  onToggleHidden,
  onHistory,
  onDelete,
}: {
  collectors: Collector[];
  loading: boolean;
  reloading: boolean;
  onReload: () => void;
  onRun: (c: Collector) => void;
  onCancel: (c: Collector) => void;
  onSettings: (c: Collector) => void;
  onSchedule: (c: Collector) => void;
  onToggleHidden: (c: Collector) => void;
  onHistory: (c: Collector) => void;
  onDelete: (c: Collector) => void;
}) {
  return (
    <Paper className="collectors-table">
      <div className="collectors-table__header">
        <div>
          <Typography variant="h6" component="h1">
            Collectors
          </Typography>
          <Typography variant="body2" color="text.secondary">
            Collectors are programs in the collectors folder that fetch addresses from a source. A
            run makes the streets, house numbers and geo objects the collector owns match what it
            returns.
          </Typography>
        </div>
        <Button
          variant="outlined"
          startIcon={<SymbolIcon name="refresh" />}
          onClick={onReload}
          disabled={reloading}
        >
          Rescan folder
        </Button>
      </div>
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Collector</TableCell>
              <TableCell>Status</TableCell>
              <TableCell>Version</TableCell>
              <TableCell>Schedule</TableCell>
              <TableCell>Last run</TableCell>
              <TableCell align="right">Actions</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {collectors.map((c) => {
              const running = c.lastRun?.status === 'running';
              return (
                <TableRow key={c.id} hover>
                  <TableCell>
                    <Typography variant="body2">{c.name || c.id}</Typography>
                    <Typography variant="caption" color="text.secondary" component="div">
                      {c.id}
                      {c.description && ` · ${localized(c.description)}`}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    <div className="collectors-table__status">
                      <Tooltip title={c.error ?? ''}>
                        <Chip
                          size="small"
                          variant="outlined"
                          color={collectorStatusColor[c.status]}
                          label={collectorStatusLabel[c.status]}
                        />
                      </Tooltip>
                      {c.hidden && (
                        <Tooltip title="Searches, suggestions and reverse geocoding leave out its addresses">
                          <Chip size="small" variant="outlined" color="warning" label="Hidden" />
                        </Tooltip>
                      )}
                    </div>
                  </TableCell>
                  <TableCell>{c.version}</TableCell>
                  <TableCell>
                    <Schedule collector={c} />
                  </TableCell>
                  <TableCell>
                    <LastRun collector={c} />
                  </TableCell>
                  <TableCell align="right" className="collectors-table__actions">
                    {running ? (
                      <Tooltip title="Cancel run">
                        <IconButton size="small" color="warning" onClick={() => onCancel(c)}>
                          <SymbolIcon name="stop" fontSize="small" />
                        </IconButton>
                      </Tooltip>
                    ) : (
                      <Tooltip title="Run now">
                        <span>
                          <IconButton
                            size="small"
                            color="primary"
                            disabled={c.status !== 'ok'}
                            onClick={() => onRun(c)}
                          >
                            <SymbolIcon name="play_arrow" fontSize="small" />
                          </IconButton>
                        </span>
                      </Tooltip>
                    )}
                    <Tooltip title="Settings">
                      <span>
                        <IconButton
                          size="small"
                          disabled={c.settingsSchema.length === 0}
                          onClick={() => onSettings(c)}
                        >
                          <SymbolIcon name="settings" fontSize="small" />
                        </IconButton>
                      </span>
                    </Tooltip>
                    <Tooltip title="Schedule">
                      <IconButton size="small" onClick={() => onSchedule(c)}>
                        <SymbolIcon name="schedule" fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={c.hidden ? 'Show addresses' : 'Hide addresses'}>
                      <IconButton size="small" onClick={() => onToggleHidden(c)}>
                        <SymbolIcon
                          name={c.hidden ? 'visibility_off' : 'visibility'}
                          fontSize="small"
                        />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title="Runs">
                      <IconButton size="small" onClick={() => onHistory(c)}>
                        <SymbolIcon name="history" fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    {c.status !== 'ok' && (
                      <Tooltip title="Delete">
                        <span>
                          <IconButton
                            size="small"
                            color="error"
                            disabled={running}
                            onClick={() => onDelete(c)}
                          >
                            <SymbolIcon name="delete" fontSize="small" />
                          </IconButton>
                        </span>
                      </Tooltip>
                    )}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </TableContainer>
      {!loading && collectors.length === 0 && (
        <Typography variant="body2" color="text.secondary" className="collectors-table__empty">
          No collectors found. Put executables into the collectors folder and rescan it.
        </Typography>
      )}
    </Paper>
  );
}
