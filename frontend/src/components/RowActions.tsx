import { IconButton, Tooltip } from '@mui/material';
import CollectorChip from './CollectorChip';
import SymbolIcon from '@/components/symbols/SymbolIcon';

/** A table row's edit and delete buttons; for a row a collector owns, which
 * can't be changed here, a chip naming the collector instead. */
export default function RowActions({
  collectorId,
  onEdit,
  onDelete,
}: {
  collectorId?: string;
  onEdit: () => void;
  onDelete: () => void;
}) {
  if (collectorId) return <CollectorChip collectorId={collectorId} />;
  return (
    <>
      <Tooltip title="Edit">
        <IconButton size="small" onClick={onEdit}>
          <SymbolIcon name="edit" fontSize="small" />
        </IconButton>
      </Tooltip>
      <Tooltip title="Delete">
        <IconButton size="small" color="error" onClick={onDelete}>
          <SymbolIcon name="delete" fontSize="small" />
        </IconButton>
      </Tooltip>
    </>
  );
}
