import { useState } from 'react';
import {
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
  FormControlLabel,
} from '@mui/material';
import type { Collector } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import { errorMessage } from '../../lib/errors';

/** Deletes a missing or invalid collector, optionally with the rows it owns. */
export default function CollectorDeleteDialog({
  collector,
  onClose,
  onDelete,
}: {
  collector: Collector | null;
  onClose: () => void;
  onDelete: (id: string, deleteData: boolean) => Promise<void>;
}) {
  const [deleteData, setDeleteData] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);
  if (!collector) return null;

  const handleDelete = async () => {
    setError(null);
    setDeleting(true);
    try {
      await onDelete(collector.id, deleteData);
    } catch (err) {
      setError(errorMessage(err));
      setDeleting(false);
    }
  };

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{`Delete ${collector.name || collector.id}?`}</DialogTitle>
      <DialogContent>
        <ErrorBanner message={error} />
        <DialogContentText>
          Its settings and runs are deleted. The streets, house numbers and geo objects it owns
          become manual ones that can be edited here, unless you delete them too.
          {collector.hidden && ' They are hidden now; as manual ones, everyone finds them again.'}
        </DialogContentText>
        <FormControlLabel
          control={
            <Checkbox checked={deleteData} onChange={(e) => setDeleteData(e.target.checked)} />
          }
          label="Also delete the rows it owns (rows others depend on become manual instead)"
        />
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={deleting}>
          Cancel
        </Button>
        <Button
          color="error"
          variant="contained"
          onClick={() => void handleDelete()}
          disabled={deleting}
        >
          Delete
        </Button>
      </DialogActions>
    </Dialog>
  );
}
