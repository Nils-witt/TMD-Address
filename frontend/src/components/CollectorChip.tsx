import { Chip, Tooltip } from '@mui/material';
import SymbolIcon from '@/components/symbols/SymbolIcon';

/** Marks a row a collector owns, which only its runs may change. */
export default function CollectorChip({ collectorId }: { collectorId: string }) {
  return (
    <Tooltip
      title={`Kept in sync by the collector "${collectorId}". Only its runs can change this.`}
    >
      <Chip
        icon={<SymbolIcon name="sync" />}
        label={`Collector ${collectorId}`}
        size="small"
        variant="outlined"
      />
    </Tooltip>
  );
}
