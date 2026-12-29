import { useState } from 'react';
import { Button, Paper, Typography } from '@mui/material';
import ErrorBanner from '../../components/ErrorBanner';
import SourceFilterFields from '../../features/transfer/SourceFilterFields';
import { countRows, totalRows } from '../../features/transfer/deleteSummary';
import {
  isSourceSelectionValid,
  NO_SOURCES,
  toSourceFilter,
  type SourceSelection,
} from '../../features/transfer/sourceSelection';
import { useConfirm } from '../../hooks/useConfirm';
import { useTransfer } from '../../hooks/useTransfer';
import { errorMessage } from '../../lib/errors';
import SymbolIcon from '@/components/symbols/SymbolIcon';

/** Deletes manual rows, those of some collectors, or both, after showing how
 * many rows that is. */
export default function DeletePanel({ collectorOptions }: { collectorOptions: string[] }) {
  const confirm = useConfirm();
  const { deleteData } = useTransfer();
  const [selection, setSelection] = useState<SourceSelection>(NO_SOURCES);
  const [busy, setBusy] = useState(false);
  const [outcome, setOutcome] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const onDelete = async () => {
    const filter = toSourceFilter(selection);
    setError(null);
    setOutcome(null);
    setBusy(true);
    try {
      const preview = await deleteData(filter, true);
      const kept =
        totalRows(preview, 'kept') > 0
          ? ` ${countRows(preview, 'kept')} are kept, because other data depends on them.`
          : '';
      if (totalRows(preview, 'deleted') === 0) {
        setOutcome(`There is nothing to delete.${kept}`);
        return;
      }

      const sources = [...(filter.manual ? ['manual data'] : []), ...filter.collectors].join(', ');
      const ok = await confirm({
        title: 'Delete data?',
        message: `Delete ${countRows(preview, 'deleted')} from: ${sources}?${kept} This can't be undone.`,
        confirmLabel: 'Delete',
        destructive: true,
      });
      if (!ok) return;

      const result = await deleteData(filter, false);
      setOutcome(`Deleted ${countRows(result, 'deleted')}.`);
      setSelection(NO_SOURCES);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Paper className="transfer-panel">
      <div>
        <Typography variant="h6" component="h1">
          Delete data
        </Typography>
        <Typography variant="body2" color="text.secondary">
          Delete the streets, house numbers and geo objects that were created manually or that
          collectors own. Only admins can delete collectors&apos; data, and a collector&apos;s next
          run adds its data again.
        </Typography>
      </div>
      <ErrorBanner message={error} />
      <SourceFilterFields
        id="delete"
        value={selection}
        onChange={(value) => {
          setSelection(value);
          setOutcome(null);
        }}
        collectorOptions={collectorOptions}
        disabled={busy}
        sourceRequired
        hint="Streets and house numbers that other data depends on are kept."
      />
      <div className="transfer-panel__actions">
        <Button
          variant="contained"
          color="error"
          startIcon={<SymbolIcon name="delete" />}
          disabled={busy || !isSourceSelectionValid(selection)}
          onClick={() => void onDelete()}
        >
          {busy ? 'Deleting…' : 'Delete…'}
        </Button>
        <Typography variant="body2" role="status">
          {outcome}
        </Typography>
      </div>
    </Paper>
  );
}
