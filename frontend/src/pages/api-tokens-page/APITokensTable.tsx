import { useState } from 'react';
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
import type { APIToken } from '../../api/types';
import { formatDateTime } from '../../lib/format';
import './APITokensTable.scss';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function APITokensTable({
  tokens,
  loading,
  onCreate,
  onRevoke,
}: {
  tokens: APIToken[];
  loading: boolean;
  onCreate: () => void;
  onRevoke: (token: APIToken) => void;
}) {
  // When the page was opened; good enough to flag expired tokens.
  const [now] = useState(Date.now);
  const date = (iso: string) => formatDateTime(iso);

  return (
    <Paper className="api-tokens-table">
      <div className="api-tokens-table__header">
        <div>
          <Typography variant="h6" component="h1">
            API tokens
          </Typography>
          <Typography variant="body2" color="text.secondary">
            {
              'Tokens let scripts and other programs call the API on your behalf. Send one as "Authorization: Bearer <token>".'
            }
          </Typography>
        </div>
        <Button variant="contained" startIcon={<SymbolIcon name="add" />} onClick={onCreate}>
          New token
        </Button>
      </div>
      <TableContainer>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Name</TableCell>
              <TableCell>Token</TableCell>
              <TableCell>Created</TableCell>
              <TableCell>Expires</TableCell>
              <TableCell>Last used</TableCell>
              <TableCell align="right">Actions</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {tokens.map((token) => {
              const expired = token.expires_at !== null && Date.parse(token.expires_at) <= now;
              return (
                <TableRow key={token.id} hover>
                  <TableCell>{token.name}</TableCell>
                  <TableCell className="api-tokens-table__prefix">{token.hint}</TableCell>
                  <TableCell>{date(token.created_at)}</TableCell>
                  <TableCell>
                    {token.expires_at ? date(token.expires_at) : 'Never'}
                    {expired && (
                      <Chip
                        label="Expired"
                        size="small"
                        color="error"
                        variant="outlined"
                        className="api-tokens-table__expired"
                      />
                    )}
                  </TableCell>
                  <TableCell>{token.last_used_at ? date(token.last_used_at) : 'Never'}</TableCell>
                  <TableCell align="right">
                    <Tooltip title="Revoke">
                      <IconButton size="small" color="error" onClick={() => onRevoke(token)}>
                        <SymbolIcon name="delete" fontSize="small" />
                      </IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </TableContainer>
      {!loading && tokens.length === 0 && (
        <Typography variant="body2" color="text.secondary" className="api-tokens-table__empty">
          You have no API tokens yet.
        </Typography>
      )}
    </Paper>
  );
}
