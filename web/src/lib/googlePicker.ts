// Minimal loader for Google's file picker, used to share one Excel workbook with the app (drive.file).
// The picker runs in Google's iframe; it only reports the chosen file ID back to us.
type PickerResponse = { action: string; docs?: { id: string }[] };

// Google sign-in already types window.google; the picker namespace is read through this narrow view.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type PickerWindow = { gapi?: { load: (name: string, callback: () => void) => void }; google?: { picker?: any } };
const pickerWindow = () => window as unknown as PickerWindow;

let loading: Promise<void> | undefined;

function loadPicker(): Promise<void> {
  if (pickerWindow().google?.picker) return Promise.resolve();
  loading ??= new Promise<void>((resolve, reject) => {
    const script = document.createElement('script');
    script.src = 'https://apis.google.com/js/api.js';
    script.async = true;
    script.onerror = () => { loading = undefined; reject(new Error('Google Picker failed to load')); };
    script.onload = () => pickerWindow().gapi ? pickerWindow().gapi!.load('picker', () => resolve()) : reject(new Error('Google Picker failed to load'));
    document.head.appendChild(script);
  });
  return loading;
}

export type PickerOptions = { fileId: string; accessToken: string; appId: string; developerKey?: string; locale?: string; title?: string };

/** Opens the picker showing only `fileId`. Resolves with the picked file ID, or null when cancelled. */
export async function pickDriveFile(options: PickerOptions): Promise<string | null> {
  await loadPicker();
  const picker = pickerWindow().google!.picker;
  return new Promise((resolve) => {
    const view = new picker.DocsView(picker.ViewId.DOCS).setFileIds(options.fileId).setMode(picker.DocsViewMode.LIST);
    let builder = new picker.PickerBuilder()
      .addView(view)
      .setOAuthToken(options.accessToken)
      .setOrigin(window.location.origin)
      .setCallback((data: PickerResponse) => {
        if (data.action === picker.Action.PICKED) resolve(data.docs?.[0]?.id ?? null);
        else if (data.action === picker.Action.CANCEL) resolve(null);
      });
    if (options.appId) builder = builder.setAppId(options.appId);
    if (options.developerKey) builder = builder.setDeveloperKey(options.developerKey);
    if (options.locale) builder = builder.setLocale(options.locale);
    if (options.title) builder = builder.setTitle(options.title);
    builder.build().setVisible(true);
  });
}
