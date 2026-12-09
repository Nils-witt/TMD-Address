import { Box, Link, Typography } from '@mui/material';
import { useAuth } from '../hooks/useAuth';
import './Footer.scss';

// What the server reports when a build wasn't stamped with its commit.
const UNKNOWN_COMMIT = 'none';

/** The version (`dev` for an untagged build) and the short commit. */
function formatBuildInfo(version: string, commit: string): string {
  const shortCommit = commit && commit !== UNKNOWN_COMMIT ? commit.slice(0, 7) : '';
  return [version, shortCommit].filter(Boolean).join(' · ');
}

export default function Footer() {
  const { config } = useAuth();
  const buildInfo = formatBuildInfo(config.version, config.commit);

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
