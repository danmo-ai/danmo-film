/**
 * The API writes some times as epoch seconds ("1797919545") and others as
 * RFC 3339. Returns an invalid Date for anything else.
 */
export function serverDate(value: string | null | undefined): Date {
  const text = String(value ?? '').trim();
  return new Date(/^\d{9,11}$/.test(text) ? Number(text) * 1000 : text);
}
