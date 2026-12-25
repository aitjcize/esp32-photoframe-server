// Case-insensitive substring match used to filter album lists by a search box.
export const matchesAlbum = (name: string, q: string) =>
  !q || (name || '').toLowerCase().includes(q.toLowerCase());

// Albums by their latest photo, the newest first; those without a date last,
// by name.
export const newestAlbumsFirst = <
  T extends { name?: string; newest_photo_at?: string | null },
>(
  albums: T[]
): T[] => {
  const at = (a: T) => Date.parse(a.newest_photo_at || '') || 0;
  return [...albums].sort(
    (a, b) =>
      at(b) - at(a) ||
      (a.name || '').localeCompare(b.name || '', undefined, {
        sensitivity: 'base',
      })
  );
};

// Sort checked albums to the top, then alphabetically — so selected albums are
// grouped and easy to find/uncheck.
export const sortCheckedFirst =
  (key: string, isChecked: (a: any) => boolean) => (a: any, b: any) => {
    const ca = isChecked(a) ? 1 : 0;
    const cb = isChecked(b) ? 1 : 0;
    if (ca !== cb) return cb - ca;
    return (a[key] || '').localeCompare(b[key] || '', undefined, {
      sensitivity: 'base',
    });
  };
