// Google Identity Services popup code flow for the shared Sheets connection. The popup returns an
// authorization code to this page; the server exchanges it, so no redirect URL is configured.
type CodeResponse = { code?: string; error?: string; state?: string };
type CodeClient = { requestCode: () => void };
type CodeClientConfig = {
  client_id: string;
  scope: string;
  ux_mode: 'popup';
  state: string;
  include_granted_scopes: boolean;
  select_account: boolean;
  callback: (response: CodeResponse) => void;
  error_callback: (error: { type: string }) => void;
};
// Google sign-in already types window.google; the OAuth namespace is read through this narrow view.
type OAuthWindow = { google?: { accounts?: { oauth2?: { initCodeClient: (config: CodeClientConfig) => CodeClient } } } };
const oauthWindow = () => window as unknown as OAuthWindow;

export const SHEETS_SCOPE = 'https://www.googleapis.com/auth/spreadsheets.readonly';
export const DRIVE_FILE_SCOPE = 'https://www.googleapis.com/auth/drive.file';

let loading: Promise<void> | undefined;

/** Loads Google Identity Services once. Call it ahead of the click so requestCode runs inside the gesture. */
export function loadGoogleOAuth(): Promise<void> {
  if (oauthWindow().google?.accounts?.oauth2) return Promise.resolve();
  loading ??= new Promise<void>((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>('script[src="https://accounts.google.com/gsi/client"]');
    const script = existing ?? document.createElement('script');
    const done = () => (oauthWindow().google?.accounts?.oauth2 ? resolve() : (loading = undefined, reject(new Error('Google sign-in failed to load'))));
    script.addEventListener('load', done, { once: true });
    script.addEventListener('error', () => { loading = undefined; reject(new Error('Google sign-in failed to load')); }, { once: true });
    if (!existing) {
      script.src = 'https://accounts.google.com/gsi/client';
      script.async = true;
      document.head.appendChild(script);
    }
  });
  return loading;
}

export const googleOAuthReady = () => Boolean(oauthWindow().google?.accounts?.oauth2);

export type PopupOutcome = { code: string } | { error: string };

/**
 * Opens Google's consent popup. Must be called synchronously from a click, with the library already loaded.
 * `onOutcome` receives the code, Google's error (for example `access_denied`), or `popup_closed`.
 */
export function requestGoogleCode(options: { clientId: string; state: string; scopes: string[]; selectAccount: boolean; onOutcome: (outcome: PopupOutcome) => void }) {
  const oauth2 = oauthWindow().google?.accounts?.oauth2;
  if (!oauth2) throw new Error('Google sign-in is not loaded');
  oauth2.initCodeClient({
    client_id: options.clientId,
    scope: options.scopes.join(' '),
    ux_mode: 'popup',
    state: options.state,
    include_granted_scopes: true,
    select_account: options.selectAccount,
    callback: (response) => {
      if (response.state !== options.state) options.onOutcome({ error: 'state_mismatch' });
      else if (response.code) options.onOutcome({ code: response.code });
      else options.onOutcome({ error: response.error || 'unknown' });
    },
    error_callback: (error) => options.onOutcome({ error: error.type === 'popup_closed' ? 'access_denied' : error.type || 'unknown' }),
  }).requestCode();
}
