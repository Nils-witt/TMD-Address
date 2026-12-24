import { Navigate, useLocation } from 'react-router';
import { Alert, Box, Button, Container, Paper, Stack, Typography } from '@mui/material';
import { useAuth } from '../hooks/useAuth';
import { useSsoSignIn } from '../hooks/useSsoSignIn';
import Footer from '../components/Footer';
import './LoginPage.scss';
import { ROUTES } from '../routes';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function LoginPage() {
  const auth = useAuth();
  const routerLocation = useLocation();
  const from = (routerLocation.state as { from?: string } | null)?.from ?? null;

  const { signIn, submitting, error } = useSsoSignIn();

  // Why the last session ended stays until the next sign-in attempt, which
  // clears it.
  const shownError = error ?? auth.sessionMessage;

  if (auth.isAuthenticated) return <Navigate to={from ?? ROUTES.root} replace />;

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
              onClick={() => void signIn(from)}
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
