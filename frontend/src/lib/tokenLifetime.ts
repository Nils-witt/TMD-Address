/** The longest a new token may be valid, in words: whole days, or hours below one. */
export function fmtMaxLifetime(seconds: number): string {
  const days = Math.floor(seconds / 86400);
  if (days >= 1) return days === 1 ? '1 day' : `${days} days`;
  const hours = Math.max(1, Math.floor(seconds / 3600));
  return hours === 1 ? '1 hour' : `${hours} hours`;
}

/** The lifetimes of `days` the server allows. 0 stands for the longest: sent
 * without an expiry, which the server takes as its own maximum, so a clock
 * that is ahead here can't exceed it. */
export function allowedLifetimes<T extends number>(
  days: readonly T[],
  maxSeconds: number | null,
): T[] {
  return days.filter((d) => maxSeconds === null || d * 86400 < maxSeconds);
}
