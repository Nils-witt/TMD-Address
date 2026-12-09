import { useState } from 'react';
import { Navigate, useLocation } from 'react-router';
import { Alert, Box, Button, Container, Paper, Stack, Typography } from '@mui/material';
import { useAuth } from '../hooks/useAuth';
import Footer from '../components/Footer';
import { errorMessage } from '../lib/errors';
import './LoginPage.scss';
import { ROUTES } from '../routes';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function LoginPage() {
  const auth = useAuth();
  const routerLocation = useLocation();
  const from = (routerLocation.state as { from?: string } | null)?.from ?? null;

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Why the last session ended stays until the next sign-in attempt, which
  // clears it.
  const shownError = error ?? auth.sessionMessage;

  if (auth.isAuthenticated) return <Navigate to={from ?? ROUTES.root} replace />;

  const handleSignIn = async () => {
    setError(null);
    setSubmitting(true);
    try {
      // Leaves the page on success.
      await auth.login(from);
    } catch (err) {
      setError(`Sign-in failed: ${errorMessage(err)}`);
      setSubmitting(false);
    }
  };

  return (
    <Box className="login-page">
      <Container maxWidth="xs" disableGutters>
        <Paper elevation={3}>
          <Stack spacing={2}>
            <Typography variant="h5" component="h1" className="login-page__title">
              Address Serve
            </Typography>
            <Typography variant="body2" color="text.secondary" className="login-page__title">
              Sign in with your organization account to manage streets and house numbers.
            </Typography>
            <Button
              variant="contained"
              fullWidth
              disabled={submitting}
              startIcon={<SymbolIcon name="login" />}
              onClick={() => void handleSignIn()}
            >
              {submitting ? 'Redirecting…' : 'Sign in with SSO'}
            </Button>
          </Stack>
          {shownError && <Alert severity="error">{shownError}</Alert>}
        </Paper>
      </Container>
      <Footer />
    </Box>
  );
}
