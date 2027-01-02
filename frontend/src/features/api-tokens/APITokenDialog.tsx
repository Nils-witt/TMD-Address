import { type SubmitEvent, useState } from 'react';
import {
  Alert,
  Button,
  IconButton,
  InputAdornment,
  MenuItem,
  Stack,
  TextField,
  Tooltip,
} from '@mui/material';
import type { APITokenInput, CreatedAPIToken } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import Modal from '../../components/Modal';
import SsoRequiredNotice from '../../components/SsoRequiredNotice';
import { errorMessage } from '../../lib/errors';
import { allowedLifetimes, fmtMaxLifetime } from '../../lib/tokenLifetime';
import './APITokenDialog.scss';
import SymbolIcon from '@/components/symbols/SymbolIcon';

/** Expiry choices in days; 0 means as long as the server allows. */
const EXPIRY_DAYS = [30, 90, 365, 0] as const;
const DEFAULT_EXPIRY_DAYS = 90;
const DAY_MS = 24 * 60 * 60 * 1000;

function expiresAt(days: number): string | null {
  return days ? new Date(Date.now() + days * DAY_MS).toISOString() : null;
}

function TokenForm({
  maxLifetimeSeconds,
  onClose,
  onSubmit,
}: {
  maxLifetimeSeconds: number | null;
  onClose: () => void;
  onSubmit: (input: APITokenInput) => Promise<void>;
}) {
  const [name, setName] = useState('');
  const [expiryDays, setExpiryDays] = useState<number>(DEFAULT_EXPIRY_DAYS);
  const choices = allowedLifetimes<number>(EXPIRY_DAYS, maxLifetimeSeconds);
  const selectedDays = choices.includes(expiryDays) ? expiryDays : 0;
  const longest =
    maxLifetimeSeconds === null ? 'Never' : `${fmtMaxLifetime(maxLifetimeSeconds)} (maximum)`;
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await onSubmit({ name: name.trim(), expires_at: expiresAt(selectedDays) });
    } catch (err) {
      setError(errorMessage(err));
      setSubmitting(false);
    }
  };

  return (
    <Stack component="form" spacing={3} className="api-token-dialog__body" onSubmit={handleSubmit}>
      <ErrorBanner message={error} />
      <TextField
        label="Name"
        helperText={'What the token is for, e.g. "import script".'}
        size="small"
        required
        autoFocus
        slotProps={{ htmlInput: { maxLength: 100 } }}
        value={name}
        onChange={(e) => setName(e.target.value)}
      />
      <TextField
        select
        label="Expiration"
        size="small"
        value={selectedDays}
        onChange={(e) => setExpiryDays(Number(e.target.value))}
      >
        {choices.map((days) => (
          <MenuItem key={days} value={days}>
            {days ? `${days} days` : longest}
          </MenuItem>
        ))}
      </TextField>
      <Stack direction="row" spacing={1} className="api-token-dialog__actions">
        <Button onClick={onClose} disabled={submitting}>
          Cancel
        </Button>
        <Button type="submit" variant="contained" disabled={submitting}>
          Create
        </Button>
      </Stack>
    </Stack>
  );
}

function CreatedToken({ token, onClose }: { token: CreatedAPIToken; onClose: () => void }) {
  const [copied, setCopied] = useState(false);
  const [copyFailed, setCopyFailed] = useState(false);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(token.token);
      setCopied(true);
    } catch {
      setCopyFailed(true);
    }
  };

  return (
    <Stack spacing={3} className="api-token-dialog__body">
      <Alert severity="warning">Copy the token now. It won't be shown again.</Alert>
      <TextField
        label={token.name}
        size="small"
        value={token.token}
        error={copyFailed}
        helperText={
          copyFailed ? 'Copying failed. Select the token and copy it manually.' : undefined
        }
        slotProps={{
          htmlInput: { readOnly: true, className: 'api-token-dialog__secret' },
          input: {
            endAdornment: (
              <InputAdornment position="end">
                <Tooltip title={copied ? 'Copied' : 'Copy'}>
                  <IconButton aria-label="Copy" onClick={() => void copy()} edge="end">
                    {copied ? <SymbolIcon name="check" /> : <SymbolIcon name="content_copy" />}
                  </IconButton>
                </Tooltip>
              </InputAdornment>
            ),
          },
        }}
        onFocus={(e) => e.target.select()}
      />
      <Stack direction="row" className="api-token-dialog__actions">
        <Button variant="contained" onClick={onClose}>
          Done
        </Button>
      </Stack>
    </Stack>
  );
}

/** Creates an API token, then shows its secret once. Give it a new `key` for
 * each opening, so it starts over at the form and the last secret is dropped,
 * while a closing dialog keeps showing what it showed. */
export default function APITokenDialog({
  open,
  maxLifetimeSeconds,
  loginRequired,
  onClose,
  onCreate,
}: {
  open: boolean;
  maxLifetimeSeconds: number | null;
  /** The server wants a more recent sign-in before it creates a token. */
  loginRequired: boolean;
  onClose: () => void;
  onCreate: (input: APITokenInput) => Promise<CreatedAPIToken>;
}) {
  const [created, setCreated] = useState<CreatedAPIToken | null>(null);

  return (
    <Modal open={open} title={created ? 'Token created' : 'New API token'} onClose={onClose}>
      {created ? (
        <CreatedToken token={created} onClose={onClose} />
      ) : loginRequired ? (
        <SsoRequiredNotice reason="recent" />
      ) : (
        <TokenForm
          maxLifetimeSeconds={maxLifetimeSeconds}
          onClose={onClose}
          onSubmit={async (input) => setCreated(await onCreate(input))}
        />
      )}
    </Modal>
  );
}
