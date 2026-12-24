import { Link, NavLink, Outlet, useLocation } from 'react-router';
import {
  Alert,
  AppBar,
  Box,
  Button,
  Container,
  IconButton,
  Menu,
  MenuItem,
  Snackbar,
  Toolbar,
  Tooltip,
  Typography,
} from '@mui/material';
import Footer from './Footer.tsx';
import { useAuth } from '../hooks/useAuth.ts';
import { useCollectorAccess } from '../hooks/useCollectors.ts';
import { useSsoSignIn } from '../hooks/useSsoSignIn.ts';
import './BaseLayout.scss';
import { useState, type MouseEvent } from 'react';
import { ROUTES } from '../routes.ts';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function BaseLayout() {
  const { username, method, logout } = useAuth();
  const { signIn, error: signInError, clearError } = useSsoSignIn();
  const { pathname } = useLocation();
  const [anchorElNav, setAnchorElNav] = useState<null | HTMLElement>(null);
  const [anchorElUser, setAnchorElUser] = useState<null | HTMLElement>(null);

  // Only members of the admin group may manage collectors.
  const collectorAccess = useCollectorAccess();
  const tabs: { to: string; label: string }[] = [
    { to: ROUTES.streets, label: 'Streets' },
    { to: ROUTES.houseNumbers, label: 'House numbers' },
    { to: ROUTES.geoObjects, label: 'Geo objects' },
    { to: ROUTES.transfer, label: 'Import & export' },
    ...(collectorAccess ? [{ to: ROUTES.collectors, label: 'Collectors' }] : []),
  ];

  const handleOpenNavMenu = (event: MouseEvent<HTMLElement>) => {
    setAnchorElNav(event.currentTarget);
  };
  const handleOpenUserMenu = (event: MouseEvent<HTMLElement>) => {
    setAnchorElUser(event.currentTarget);
  };

  const handleCloseNavMenu = () => {
    setAnchorElNav(null);
  };

  const handleCloseUserMenu = () => {
    setAnchorElUser(null);
  };

  const handleLogout = () => {
    handleCloseUserMenu();
    void logout();
  };

  const handleSsoSignIn = () => {
    handleCloseUserMenu();
    void signIn(pathname);
  };

  return (
    <Box className="base-layout">
      <AppBar position="static" className="base-layout__app-bar">
        <Container maxWidth="xl">
          <Toolbar disableGutters>
            <Box className="base-layout__nav-toggle">
              <IconButton
                size="large"
                aria-label="Open navigation menu"
                aria-controls="nav-menu"
                aria-haspopup="true"
                onClick={handleOpenNavMenu}
                color="inherit"
              >
                <SymbolIcon name="menu" />
              </IconButton>
              <Menu
                id="nav-menu"
                anchorEl={anchorElNav}
                anchorOrigin={{
                  vertical: 'bottom',
                  horizontal: 'left',
                }}
                transformOrigin={{
                  vertical: 'top',
                  horizontal: 'left',
                }}
                open={Boolean(anchorElNav)}
                onClose={handleCloseNavMenu}
              >
                {tabs.map((tab) => (
                  <MenuItem
                    key={tab.to}
                    component={NavLink}
                    to={tab.to}
                    onClick={handleCloseNavMenu}
                  >
                    {tab.label}
                  </MenuItem>
                ))}
              </Menu>
            </Box>

            <Typography
              variant="h6"
              noWrap
              component={Link}
              to={ROUTES.root}
              className="base-layout__brand"
            >
              Address Serve
            </Typography>

            <Box className="base-layout__nav">
              {tabs.map((tab) => (
                <Button
                  key={tab.to}
                  component={NavLink}
                  to={tab.to}
                  className="base-layout__nav-link"
                >
                  {tab.label}
                </Button>
              ))}
              <Button href="/docs" target="_blank" className="base-layout__nav-link">
                API docs
              </Button>
            </Box>
            <Box className="base-layout__actions">
              <Tooltip title="Account">
                <Button
                  onClick={handleOpenUserMenu}
                  aria-controls="user-menu"
                  aria-haspopup="true"
                  className="base-layout__user-button"
                >
                  {username}
                </Button>
              </Tooltip>
              <Menu
                id="user-menu"
                anchorEl={anchorElUser}
                anchorOrigin={{
                  vertical: 'bottom',
                  horizontal: 'right',
                }}
                transformOrigin={{
                  vertical: 'top',
                  horizontal: 'right',
                }}
                open={Boolean(anchorElUser)}
                onClose={handleCloseUserMenu}
              >
                <MenuItem component={Link} to={ROUTES.apiTokens} onClick={handleCloseUserMenu}>
                  API tokens
                </MenuItem>
                {/* Logging out of a certificate session would only sign in again. */}
                {method === 'certificate' ? (
                  <MenuItem onClick={handleSsoSignIn}>Sign in with SSO</MenuItem>
                ) : (
                  <MenuItem onClick={handleLogout}>Logout</MenuItem>
                )}
              </Menu>
            </Box>
          </Toolbar>
        </Container>
      </AppBar>

      <Container maxWidth="xl" className="base-layout__content">
        <Outlet />
      </Container>
      <Footer />
      <Snackbar open={signInError !== null} onClose={clearError}>
        <Alert severity="error" onClose={clearError}>
          {signInError}
        </Alert>
      </Snackbar>
    </Box>
  );
}
