import { useApi } from './useApi';
import { queryKeys } from '../api/queryKeys';
import { useApiQuery } from './useApiQuery';
import type { APITokenList } from '../api/types';

const NO_API_TOKENS: APITokenList = {
  tokens: [],
  max_lifetime_seconds: null,
  login_required: false,
};

/** The signed-in user's API tokens, newest first, and what applies to a new
 * one. */
export function useAPITokens() {
  const api = useApi();
  return useApiQuery(
    { queryKey: queryKeys.apiTokens, queryFn: () => api.listAPITokens() },
    NO_API_TOKENS,
  );
}
