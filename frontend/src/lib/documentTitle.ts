import { ROUTES } from '../routes';

// The tab title is "<page> - <application> - TMD" in every TMD UI, so tabs of
// the different services can be told apart.
const APPLICATION = 'Address';

const PAGE_NAMES: Readonly<Record<string, string>> = {
  [ROUTES.login]: 'Login',
  [ROUTES.callback]: 'Login',
  [ROUTES.streets]: 'Streets',
  [ROUTES.houseNumbers]: 'House numbers',
  [ROUTES.geoObjects]: 'Geo objects',
  [ROUTES.transfer]: 'Import & export',
  [ROUTES.collectors]: 'Collectors',
  [ROUTES.apiTokens]: 'API tokens',
};

const STREET_PATH = new RegExp(`^${ROUTES.streets}/[^/]+$`);

/** documentTitle is the browser tab title for a path; a path without a page
 * of its own gets "Address - TMD". */
export function documentTitle(pathname: string): string {
  const path = pathname.replace(/\/+$/, '');
  const page = PAGE_NAMES[path] ?? (STREET_PATH.test(path) ? 'Street' : undefined);
  return [page, APPLICATION, 'TMD'].filter(Boolean).join(' - ');
}
