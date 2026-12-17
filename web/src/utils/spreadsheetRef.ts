// Mirrors sheetsconnection.ParseSpreadsheetRef so input is validated locally before asking the server.
const SPREADSHEET_ID = /^[A-Za-z0-9_-]{20,128}$/;

/** Extracts a spreadsheet ID from a bare ID or a docs.google.com/spreadsheets/d/{id} URL; returns null otherwise. */
export function parseSpreadsheetRef(input: string): string | null {
  const value = input.trim();
  if (SPREADSHEET_ID.test(value)) return value;
  let url: URL;
  try {
    url = new URL(value.includes('://') ? value : `https://${value}`);
  } catch {
    return null;
  }
  if ((url.protocol !== 'https:' && url.protocol !== 'http:') || url.hostname.toLowerCase() !== 'docs.google.com') return null;
  const segments = url.pathname.replace(/^\/+|\/+$/g, '').split('/');
  if (segments[0] !== 'spreadsheets') return null;
  for (let i = 1; i + 1 < segments.length; i++) {
    if (segments[i] === 'd') return SPREADSHEET_ID.test(segments[i + 1]) ? segments[i + 1] : null;
  }
  return null;
}

export const spreadsheetUrl = (id: string) => `https://docs.google.com/spreadsheets/d/${encodeURIComponent(id)}/edit`;
