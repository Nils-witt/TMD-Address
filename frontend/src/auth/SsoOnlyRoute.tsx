import type { ReactNode } from 'react';
import SsoRequiredNotice from '../components/SsoRequiredNotice';
import { useAuth } from '../hooks/useAuth';

/** Guards the token pages, which the server refuses to a client certificate. */
export default function SsoOnlyRoute({ children }: { children: ReactNode }) {
  const { method } = useAuth();
  if (method === 'certificate') return <SsoRequiredNotice />;
  return <>{children}</>;
}
