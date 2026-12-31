import { describe, it, expect } from 'vitest';
import { useSnackbar } from './useSnackbar';

describe('useSnackbar', () => {
  it('shares one snackbar between callers and colors errors', () => {
    const a = useSnackbar();
    const b = useSnackbar();
    a.showMessage('Saved');
    expect(b.snackbar).toMatchObject({
      show: true,
      message: 'Saved',
      color: 'success',
    });
    b.snackbar.show = false;
    b.showMessage('Failed', true);
    expect(a.snackbar).toMatchObject({
      show: true,
      message: 'Failed',
      color: 'error',
    });
    // A new one each time, which stays for its full time
    const { shown } = a.snackbar;
    a.showMessage('Failed', true);
    expect(a.snackbar.shown).toBe(shown + 1);
  });
});
