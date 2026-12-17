import { Box, Link, Typography } from '@mui/material';
import { useAuth } from '../hooks/useAuth';
import { buildLabel } from '../lib/buildLabel';
import './Footer.scss';

export default function Footer() {
  const { config } = useAuth();
  const buildInfo = buildLabel(config.version, config.commit);

  return (
    <Box component="footer" className="footer">
      <Typography variant="caption" color="text.secondary">
        &copy; 2026 Nils Witt &middot; Address Serve &middot;{' '}
        <Link
          href="https://github.com/Nils-witt/TMD-Address"
          target="_blank"
          rel="noopener noreferrer"
          color="inherit"
        >
          GitHub
        </Link>
        {buildInfo && ` · ${buildInfo}`}
      </Typography>
    </Box>
  );
}
