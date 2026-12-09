import { useState } from 'react';
import {
  Button,
  FormControl,
  FormControlLabel,
  FormLabel,
  Paper,
  Radio,
  RadioGroup,
  Typography,
} from '@mui/material';
import type { ImportMode, ImportResult } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import SourceFilterFields from '../../features/transfer/SourceFilterFields';
import {
  ALL_SOURCES,
  isSourceSelectionValid,
  toSourceFilter,
  type SourceSelection,
} from '../../features/transfer/sourceSelection';
import { useConfirm } from '../../hooks/useConfirm';
import { useTransfer } from '../../hooks/useTransfer';
import { errorMessage } from '../../lib/errors';
import ImportResultTable from './ImportResultTable';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function ImportPanel({ collectorOptions }: { collectorOptions: string[] }) {
  const confirm = useConfirm();
  const { importFile } = useTransfer();
  const [file, setFile] = useState<File | null>(null);
  const [selection, setSelection] = useState<SourceSelection>(ALL_SOURCES);
  const [mode, setMode] = useState<ImportMode>('skip');
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<ImportResult | null>(null);
  const [error, setError] = useState<string | null>(null);

  // A result is only true of the file and options it was computed for.
  const changed = <T,>(set: (value: T) => void) => {
    return (value: T) => {
      set(value);
      setResult(null);
    };
  };

  const run = async (dryRun: boolean) => {
    if (!file) return;
    if (!dryRun) {
      const ok = await confirm({
        title: 'Import file?',
        message: `Import ${file.name}? All rows are written together, or none if anything fails.`,
        confirmLabel: 'Import',
      });
      if (!ok) return;
    }
    setError(null);
    setBusy(true);
    try {
      setResult(await importFile(file, { filter: toSourceFilter(selection), mode, dryRun }));
    } catch (err) {
      setResult(null);
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const ready = file !== null && !busy && isSourceSelectionValid(selection);

  return (
    <Paper className="transfer-panel">
      <div>
        <Typography variant="h6" component="h1">
          Import
        </Typography>
        <Typography variant="body2" color="text.secondary">
          Import a file downloaded here. Rows are matched to stored ones by their address or name;
          new rows are created as manual rows. Rows a collector owns are never changed.
        </Typography>
      </div>
      <ErrorBanner message={error} />
      <div className="transfer-panel__actions">
        <Button
          component="label"
          variant="outlined"
          startIcon={<SymbolIcon name="upload_file" />}
          disabled={busy}
        >
          Choose file
          <input
            type="file"
            accept="application/json,.json"
            hidden
            onChange={(e) => {
              changed(setFile)(e.target.files?.[0] ?? null);
              // Lets the same file be chosen again after it was edited.
              e.target.value = '';
            }}
          />
        </Button>
        <Typography variant="body2" className="transfer-panel__file-name">
          {file ? file.name : 'No file chosen'}
        </Typography>
      </div>
      <SourceFilterFields
        id="import"
        value={selection}
        onChange={changed(setSelection)}
        collectorOptions={collectorOptions}
        disabled={busy}
      />
      <FormControl disabled={busy}>
        <FormLabel id="import-mode">Rows that are already stored</FormLabel>
        <RadioGroup
          aria-labelledby="import-mode"
          value={mode}
          onChange={(e) => changed(setMode)(e.target.value as ImportMode)}
        >
          <FormControlLabel value="skip" control={<Radio />} label="Keep them as they are" />
          <FormControlLabel
            value="update"
            control={<Radio />}
            label="Overwrite manual rows with the file's values"
          />
        </RadioGroup>
      </FormControl>
      <div className="transfer-panel__actions">
        <Button variant="outlined" disabled={!ready} onClick={() => void run(true)}>
          Preview
        </Button>
        <Button variant="contained" disabled={!ready} onClick={() => void run(false)}>
          {busy ? 'Importing…' : 'Import'}
        </Button>
      </div>
      {result && <ImportResultTable result={result} />}
    </Paper>
  );
}
