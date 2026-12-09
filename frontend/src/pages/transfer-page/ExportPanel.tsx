import { useState } from 'react';
import { Button, Paper, Typography } from '@mui/material';
import ErrorBanner from '../../components/ErrorBanner';
import SourceFilterFields from '../../features/transfer/SourceFilterFields';
import {
  ALL_SOURCES,
  isSourceSelectionValid,
  toSourceFilter,
  type SourceSelection,
} from '../../features/transfer/sourceSelection';
import { useTransfer } from '../../hooks/useTransfer';
import { errorMessage } from '../../lib/errors';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function ExportPanel({ collectorOptions }: { collectorOptions: string[] }) {
  const { downloadExport } = useTransfer();
  const [selection, setSelection] = useState<SourceSelection>(ALL_SOURCES);
  const [exporting, setExporting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const onExport = async () => {
    setError(null);
    setExporting(true);
    try {
      await downloadExport(toSourceFilter(selection));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setExporting(false);
    }
  };

  return (
    <Paper className="transfer-panel">
      <div>
        <Typography variant="h6" component="h1">
          Export
        </Typography>
        <Typography variant="body2" color="text.secondary">
          Download streets, house numbers and geo objects as a JSON file, to back them up or to
          import them into another instance.
        </Typography>
      </div>
      <ErrorBanner message={error} />
      <SourceFilterFields
        id="export"
        value={selection}
        onChange={setSelection}
        collectorOptions={collectorOptions}
        disabled={exporting}
      />
      <div className="transfer-panel__actions">
        <Button
          variant="contained"
          startIcon={<SymbolIcon name="download" />}
          disabled={exporting || !isSourceSelectionValid(selection)}
          onClick={() => void onExport()}
        >
          {exporting ? 'Exporting…' : 'Download export'}
        </Button>
      </div>
    </Paper>
  );
}
