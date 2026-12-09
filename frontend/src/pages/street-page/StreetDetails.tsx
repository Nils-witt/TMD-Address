import { Button, Link, Paper, Stack, Typography } from '@mui/material';
import type { Street } from '../../api/types';
import { formatCoordinates, osmUrl } from '../../lib/format';
import CollectorChip from '../../components/CollectorChip';
import './StreetDetails.scss';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function StreetDetails({
  street,
  onEdit,
  onDelete,
}: {
  street: Street;
  onEdit: () => void;
  onDelete: () => void;
}) {
  return (
    <Paper className="street-details">
      <div className="street-details__text">
        <Typography variant="h5" component="h1">
          {street.name}
        </Typography>
        <Typography variant="body1" color="text.secondary">
          {[street.district, street.city, street.country].filter(Boolean).join(' · ')}
        </Typography>
        <Typography variant="body2" color="text.secondary">
          Coordinates:{' '}
          <Link
            href={osmUrl(street.latitude, street.longitude)}
            target="_blank"
            rel="noopener noreferrer"
            className="street-details__coordinates"
          >
            {formatCoordinates(street.latitude, street.longitude)}
          </Link>
        </Typography>
      </div>
      <Stack direction="row" spacing={1} className="street-details__actions">
        {street.collectorId ? (
          <CollectorChip collectorId={street.collectorId} />
        ) : (
          <>
            <Button variant="outlined" startIcon={<SymbolIcon name="edit" />} onClick={onEdit}>
              Edit
            </Button>
            <Button
              variant="outlined"
              color="error"
              startIcon={<SymbolIcon name="delete" />}
              onClick={onDelete}
            >
              Delete
            </Button>
          </>
        )}
      </Stack>
    </Paper>
  );
}
