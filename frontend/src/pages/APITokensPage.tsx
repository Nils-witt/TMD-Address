import { useState } from 'react';
import type { APIToken, APITokenInput } from '../api/types';
import ErrorBanner from '../components/ErrorBanner';
import APITokenDialog from '../features/api-tokens/APITokenDialog';
import { useApi } from '../hooks/useApi';
import { useAPITokens } from '../hooks/useAPITokens';
import { useConfirm } from '../hooks/useConfirm';
import { useInvalidate } from '../hooks/useInvalidate';
import { errorMessage } from '../lib/errors';
import APITokensTable from './api-tokens-page/APITokensTable';

export default function APITokensPage() {
  const api = useApi();
  const confirm = useConfirm();
  const invalidate = useInvalidate();
  const { data: list, error: loadError, loading } = useAPITokens();

  const [dialogOpen, setDialogOpen] = useState(false);
  // Bumped on each opening, so the dialog remounts with an empty form.
  const [dialogKey, setDialogKey] = useState(0);
  const [error, setError] = useState<string | null>(null);

  const openDialog = () => {
    setDialogKey((k) => k + 1);
    setDialogOpen(true);
  };

  const onCreate = async (input: APITokenInput) => {
    try {
      return await api.createAPIToken(input);
    } finally {
      // Also after a refusal: the sign-in may have become too old meanwhile.
      await invalidate('apiTokens');
    }
  };

  const onRevoke = async (token: APIToken) => {
    const ok = await confirm({
      title: 'Revoke token?',
      message: `Revoke the token "${token.name}"? Programs using it will lose access immediately.`,
      confirmLabel: 'Revoke',
      destructive: true,
    });
    if (!ok) return;
    setError(null);
    try {
      await api.deleteAPIToken(token.id);
      await invalidate('apiTokens');
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <>
      <ErrorBanner message={error ?? loadError} />
      <APITokensTable
        tokens={list.tokens}
        loading={loading}
        onCreate={openDialog}
        onRevoke={(token) => void onRevoke(token)}
      />
      <APITokenDialog
        key={dialogKey}
        open={dialogOpen}
        maxLifetimeSeconds={list.max_lifetime_seconds}
        loginRequired={list.login_required}
        onClose={() => setDialogOpen(false)}
        onCreate={onCreate}
      />
    </>
  );
}
