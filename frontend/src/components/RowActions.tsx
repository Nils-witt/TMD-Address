import { IconButton, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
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
  const { t } = useTranslation();
  if (collectorId) return <CollectorChip collectorId={collectorId} />;
  return (
    <>
      <Tooltip title={t('common.edit')}>
        <IconButton size="small" onClick={onEdit}>
          <SymbolIcon name="edit" fontSize="small" />
        </IconButton>
      </Tooltip>
      <Tooltip title={t('common.delete')}>
        <IconButton size="small" color="error" onClick={onDelete}>
          <SymbolIcon name="delete" fontSize="small" />
        </IconButton>
      </Tooltip>
    </>
  );
}
