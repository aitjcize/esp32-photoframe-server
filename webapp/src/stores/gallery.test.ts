import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { fakeBackend, flushPromises, freshPinia } from '../test/helpers';
import { useGalleryStore } from './gallery';
import { useSettingsStore } from './settings';
import { useConnectionsStore } from './connections';

let backend: ReturnType<typeof fakeBackend>;

beforeEach(() => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
  backend?.restore();
  vi.useRealTimers();
});

function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

describe('gallery store: photos', () => {
  it('fetchPhotos asks for the page of the current source, connection and album', async () => {
    backend = fakeBackend({
      'GET gallery/photos': { data: { photos: [{ id: 1 }], total: 100 } },
    });
    freshPinia();
    const g = useGalleryStore();
    g.source = 'immich';
    g.connectionId = 3;
    g.album = 7;
    g.page = 3;
    await g.fetchPhotos();
    expect(backend.seen[0].query).toEqual({
      source: 'immich',
      limit: '48',
      offset: '96',
      connection_id: '3',
      album: '7',
    });
    expect(g.photos).toEqual([{ id: 1 }]);
    expect(g.totalPhotos).toBe(100);
    expect(g.totalPages).toBe(3);
    expect(g.loading).toBe(false);
  });

  it('drops a slow answer for a source the user already left', async () => {
    const slow = deferred<{ data: any }>();
    backend = fakeBackend({
      'GET gallery/photos': (req) =>
        req.query.source === 'gallery'
          ? slow.promise
          : { data: { photos: [{ id: 'immich' }], total: 1 } },
    });
    freshPinia();
    const g = useGalleryStore();
    const first = g.fetchPhotos(); // gallery, still loading
    g.setSource('immich', 4);
    await flushPromises();
    expect(g.photos).toEqual([{ id: 'immich' }]);
    slow.resolve({ data: { photos: [{ id: 'gallery' }], total: 9 } });
    await first;
    expect(g.photos).toEqual([{ id: 'immich' }]);
    expect(g.totalPhotos).toBe(1);
    expect(g.loading).toBe(false);
  });

  it('keeps the photos it has when a fetch fails', async () => {
    backend = fakeBackend({ 'GET gallery/photos': { status: 500 } });
    freshPinia();
    const g = useGalleryStore();
    g.photos = [{ id: 5 }];
    await g.fetchPhotos();
    expect(g.photos).toEqual([{ id: 5 }]);
    expect(g.loading).toBe(false);
  });

  it('setSource and setAlbum start over on the first page', async () => {
    backend = fakeBackend({
      'GET gallery/photos': { data: { photos: [], total: 0 } },
    });
    freshPinia();
    const g = useGalleryStore();
    g.page = 4;
    g.album = 2;
    g.setSource('synology_photos', 8);
    expect(g).toMatchObject({
      source: 'synology_photos',
      connectionId: 8,
      page: 1,
      album: null,
    });
    g.page = 3;
    g.setAlbum(11);
    expect(g.page).toBe(1);
    expect(g.album).toBe(11);
    await flushPromises();
    expect(backend.seen[backend.seen.length - 1].query.album).toBe('11');
  });

  it('nextPage and previousPage stay within the pages there are', async () => {
    backend = fakeBackend({
      'GET gallery/photos': { data: { photos: [], total: 100 } },
    });
    freshPinia();
    const g = useGalleryStore();
    await g.fetchPhotos();
    g.previousPage();
    expect(g.page).toBe(1);
    g.nextPage();
    g.nextPage();
    g.nextPage();
    expect(g.page).toBe(3);
    g.previousPage();
    expect(g.page).toBe(2);
  });

  it('deleteAllPhotos scopes to the connection when there is one, else the source', async () => {
    vi.useFakeTimers();
    backend = fakeBackend({
      'DELETE gallery/photos': (req) => ({
        data: req.query.connection_id ? { message: 'Deleted 4 photos' } : {},
      }),
      'GET gallery/photos': { data: { photos: [], total: 0 } },
    });
    freshPinia();
    const g = useGalleryStore();
    g.connectionId = 6;
    g.page = 2;
    await g.deleteAllPhotos();
    expect(g.importMessage).toBe('Deleted 4 photos');
    expect(g.page).toBe(1);
    g.connectionId = null;
    g.source = 'gallery';
    await g.deleteAllPhotos();
    expect(g.importMessage).toBe('All photos deleted successfully!');
    expect(backend.calls('DELETE gallery/photos').map((r) => r.query)).toEqual([
      { connection_id: '6' },
      { source: 'gallery' },
    ]);
    vi.advanceTimersByTime(5000);
    expect(g.importMessage).toBe('');
  });

  it('deletePhotos goes to the last page when its own is left empty', async () => {
    let total = 49;
    backend = fakeBackend({
      'POST gallery/photos/delete': (req) => {
        if (req.body.ids.includes(9)) return { status: 500 };
        total = 48;
        return { data: { count: 1 } };
      },
      'GET gallery/photos': (req) => ({
        data: { photos: +req.query.offset < total ? [{ id: 3 }] : [], total },
      }),
    });
    freshPinia();
    const g = useGalleryStore();
    g.page = 2;
    await g.deletePhotos([49]);
    expect(g.page).toBe(1);
    expect(g.photos).toEqual([{ id: 3 }]);
    await expect(g.deletePhotos([9])).rejects.toMatchObject({
      response: { status: 500 },
    });
    // The failed delete leaves the list as it was.
    expect(g.photos).toEqual([{ id: 3 }]);
  });
});

describe('gallery store: albums and uploads', () => {
  it('album actions call their endpoints, reload the albums and ask for a refresh', async () => {
    let albums = [{ id: 1, name: 'Family' }];
    backend = fakeBackend({
      'GET albums': () => ({ data: albums }),
      'POST gallery/albums': (req) => {
        albums = [...albums, { id: 2, name: req.body.name }];
        return { data: { id: 2 } };
      },
      'PUT gallery/albums/2': (req) => {
        albums = albums.map((a) =>
          a.id === 2 ? { ...a, name: req.body.name } : a
        );
        return { data: {} };
      },
      'DELETE gallery/albums/2': () => {
        albums = albums.filter((a) => a.id !== 2);
        return { data: {} };
      },
    });
    freshPinia();
    const g = useGalleryStore();
    await expect(g.createAlbum('Art')).resolves.toEqual({ id: 2 });
    expect(g.albums.map((a) => a.name)).toEqual(['Family', 'Art']);
    await g.renameAlbum(2, 'Paintings');
    expect(g.albums[1].name).toBe('Paintings');
    g.album = 2;
    await g.deleteAlbum(2, true);
    expect(g.album).toBeNull();
    expect(g.albums).toHaveLength(1);
    expect(g.refreshSignal).toBe(3);
    expect(backend.calls('DELETE gallery/albums/2')[0].query).toEqual({
      photos: 'true',
    });
    expect(backend.calls('GET albums')[0].query).toEqual({ source: 'gallery' });
  });

  it('deleteAlbum without photos keeps the selected album when it is another one', async () => {
    backend = fakeBackend({
      'DELETE gallery/albums/5': { data: {} },
      'GET albums': { data: [] },
    });
    freshPinia();
    const g = useGalleryStore();
    g.album = 4;
    await g.deleteAlbum(5, false);
    expect(g.album).toBe(4);
    expect(backend.seen[0].query).toEqual({});
  });

  it('fetchAlbums keeps the old list when the server fails', async () => {
    backend = fakeBackend({ 'GET albums': { status: 500 } });
    freshPinia();
    const g = useGalleryStore();
    g.albums = [{ id: 1 }];
    await g.fetchAlbums();
    expect(g.albums).toEqual([{ id: 1 }]);
  });

  it('setPhotosAlbum files the photos and refreshes albums and photos', async () => {
    backend = fakeBackend({
      'PUT gallery/photos/album': { data: {} },
      'GET albums': { data: [{ id: 1, asset_count: 1 }] },
      'GET gallery/photos': { data: { photos: [{ id: 9 }], total: 1 } },
    });
    freshPinia();
    const g = useGalleryStore();
    await g.setPhotosAlbum([9, 8], null);
    expect(backend.calls('PUT gallery/photos/album')[0].body).toEqual({
      ids: [9, 8],
      album_id: null,
    });
    expect(g.albums).toEqual([{ id: 1, asset_count: 1 }]);
    expect(g.photos).toEqual([{ id: 9 }]);
  });

  it('uploadFiles posts each file with its caption and album, then reports the count', async () => {
    vi.useFakeTimers();
    backend = fakeBackend({
      'POST gallery/upload': { data: {} },
      'GET gallery/photos': { data: { photos: [], total: 2 } },
      'GET albums': { data: [] },
    });
    freshPinia();
    const g = useGalleryStore();
    const files = [
      new File(['a'], 'a.jpg', { type: 'image/jpeg' }),
      new File(['b'], 'b.jpg', { type: 'image/jpeg' }),
    ];
    await g.uploadFiles(files, 'hello', 3);
    const posts = backend.calls('POST gallery/upload');
    expect(posts).toHaveLength(2);
    const fd = posts[0].body as FormData;
    expect((fd.get('file') as File).name).toBe('a.jpg');
    expect(fd.get('caption')).toBe('hello');
    expect(fd.get('album_id')).toBe('3');
    expect(g.importMessage).toBe('Uploaded 2 photos.');
    expect(backend.calls('GET albums')).toHaveLength(1);
    expect(g.loading).toBe(false);
    vi.advanceTimersByTime(5000);
    expect(g.importMessage).toBe('');
  });

  it('uploadFiles of one unfiled photo says "photo" and skips the album reload', async () => {
    backend = fakeBackend({
      'POST gallery/upload': { data: {} },
      'GET gallery/photos': { data: { photos: [], total: 1 } },
    });
    freshPinia();
    const g = useGalleryStore();
    await g.uploadFiles([new File(['a'], 'a.jpg')]);
    const fd = backend.calls('POST gallery/upload')[0].body as FormData;
    expect(fd.get('caption')).toBeNull();
    expect(fd.get('album_id')).toBeNull();
    expect(g.importMessage).toBe('Uploaded 1 photo.');
    expect(backend.calls('GET albums')).toHaveLength(0);
  });

  it('uploadFiles shows the server error and does nothing for no files', async () => {
    backend = fakeBackend({
      'POST gallery/upload': { status: 400, data: { error: 'not an image' } },
    });
    freshPinia();
    const g = useGalleryStore();
    await g.uploadFiles([]);
    expect(backend.seen).toHaveLength(0);
    await g.uploadFiles([new File(['x'], 'x.txt')]);
    expect(g.importMessage).toBe('not an image');
    expect(g.loading).toBe(false);
  });
});

describe('gallery store: Google picker', () => {
  const google = (id: number, connected = true) => ({
    id,
    source: 'google_photos',
    name: `G${id}`,
    enabled: true,
    connected,
    config: {},
    created_at: '',
  });

  function setup(connections: any[]) {
    freshPinia();
    const settings = useSettingsStore();
    settings.settings = {
      google_client_id: 'cid',
      has_google_client_secret: true,
    };
    const conns = useConnectionsStore();
    conns.connections = connections;
    conns.loaded = true;
    const g = useGalleryStore();
    g.source = 'google_photos';
    return g;
  }

  it.each([
    ['synology_photos', 'Use the Sync button in Synology settings'],
    ['immich', 'Use the Sync button in Immich settings'],
    [
      'nextcloud_memories',
      'Use the Sync button in Nextcloud Memories settings',
    ],
    ['gallery', 'Use the Upload button'],
  ] as const)(
    'on %s it points elsewhere instead of opening',
    async (source, msg) => {
      backend = fakeBackend();
      const g = setup([google(1)]);
      g.source = source;
      await g.startPicker();
      expect(g.importMessage).toContain(msg);
      expect(backend.seen).toHaveLength(0);
    }
  );

  it('asks for the OAuth client first when it is not configured', async () => {
    backend = fakeBackend();
    const g = setup([google(1)]);
    useSettingsStore().settings = { google_client_id: 'cid' };
    await g.startPicker();
    expect(g.importMessage).toMatch(/configure Google Photos Credentials/);
  });

  it.each([
    [[], undefined, /Connect a Google account/],
    [[google(1), google(2)], undefined, /Choose which Google account/],
    [[google(1, false)], 1, /Connect a Google account/],
  ])(
    'with %j connections and target %s it asks the user to pick',
    async (conns, target, msg) => {
      backend = fakeBackend();
      const g = setup(conns);
      await g.startPicker(target);
      expect(g.importMessage).toMatch(msg);
    }
  );

  it('opens the picker for the one account, polls until done and reports the import', async () => {
    vi.useFakeTimers();
    let polls = 0;
    backend = fakeBackend({
      'GET connections/2/google/picker/session': {
        data: { id: 'sess', pickerUri: 'https://picker' },
      },
      'GET connections/2/google/picker/poll/sess': () => ({
        data: { complete: ++polls >= 2 },
      }),
      'POST connections/2/google/picker/process/sess': {
        status: 200,
        data: { count: 3 },
      },
      'GET gallery/photos': { data: { photos: [], total: 3 } },
    });
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    const g = setup([google(2)]);
    await g.startPicker();
    expect(open).toHaveBeenCalledWith(
      'https://picker',
      'GooglePicker',
      expect.stringContaining('width=800')
    );
    expect(g.loading).toBe(true);
    await vi.advanceTimersByTimeAsync(2000);
    expect(polls).toBe(1);
    await vi.advanceTimersByTimeAsync(2000);
    expect(polls).toBe(2);
    expect(g.importMessage).toBe('Successfully added 3 photos!');
    expect(g.loading).toBe(false);
    // The poll stopped once complete.
    await vi.advanceTimersByTimeAsync(6000);
    expect(polls).toBe(2);
  });

  it('stops waiting for an import whose session the server lost', async () => {
    vi.useFakeTimers();
    backend = fakeBackend({
      'POST connections/2/google/picker/process/s': { status: 202, data: {} },
      'GET connections/2/google/picker/progress/s': { status: 404, data: {} },
      'GET gallery/photos': { data: { photos: [{ id: 1 }], total: 1 } },
    });
    const g = setup([google(2)]);
    g.connectionId = 2;
    await g.processPicker(2, 's');
    expect(g.loading).toBe(true);
    await vi.advanceTimersByTimeAsync(2000);
    expect(g.importMessage).toMatch(/Lost track of the import/);
    expect(g.loading).toBe(false);
    expect(g.photos).toHaveLength(1);
    // no more polling
    const polls = backend.calls(
      'GET connections/2/google/picker/progress/s'
    ).length;
    await vi.advanceTimersByTimeAsync(10000);
    expect(
      backend.calls('GET connections/2/google/picker/progress/s')
    ).toHaveLength(polls);
  });

  it('lets another source load while a Google import runs', async () => {
    vi.useFakeTimers();
    backend = fakeBackend({
      'POST connections/2/google/picker/process/s': { status: 202, data: {} },
      'GET connections/2/google/picker/progress/s': {
        data: { status: 'running', processed: 1 },
      },
      'GET gallery/photos': {
        data: { photos: [{ id: 1 }], total: 1 },
      },
    });
    const g = setup([google(2)]);
    g.connectionId = 2;
    await g.processPicker(2, 's');
    expect(g.loading).toBe(true);
    // The user moves to the local gallery while the import keeps running
    g.source = 'gallery';
    g.connectionId = null;
    await g.fetchPhotos();
    expect(g.photos).toHaveLength(1);
    expect(g.loading).toBe(false);
    // ...and back: the import's connection loads until the import is done
    g.source = 'google_photos';
    g.connectionId = 2;
    await g.fetchPhotos();
    expect(g.loading).toBe(true);
  });

  it('follows a long import through its progress until it errors', async () => {
    vi.useFakeTimers();
    const progress = [
      { status: 'running', processed: 1 },
      { status: 'error', error: 'quota exceeded' },
    ];
    backend = fakeBackend({
      'POST connections/2/google/picker/process/s': { status: 202, data: {} },
      'GET connections/2/google/picker/progress/s': () => ({
        data: progress.shift(),
      }),
      'GET gallery/photos': { data: { photos: [], total: 0 } },
    });
    const g = setup([google(2)]);
    g.connectionId = 2;
    g.loading = true;
    await g.processPicker(2, 's');
    await vi.advanceTimersByTimeAsync(2000);
    expect(g.importMessage).toBe('');
    expect(backend.calls('GET gallery/photos')).toHaveLength(1);
    // The photos fetched midway do not end the import's loading state.
    expect(g.loading).toBe(true);
    await vi.advanceTimersByTimeAsync(2000);
    expect(g.importMessage).toBe('Error: quota exceeded');
    expect(g.loading).toBe(false);
  });

  it('reports a finished long import', async () => {
    vi.useFakeTimers();
    backend = fakeBackend({
      'GET connections/2/google/picker/progress/s': {
        data: { status: 'done', processed: 7 },
      },
      'GET gallery/photos': { data: { photos: [], total: 7 } },
    });
    const g = setup([google(2)]);
    g.loading = true;
    g.pollProgress(2, 's');
    await vi.advanceTimersByTimeAsync(2000);
    expect(g.importMessage).toBe('Successfully added 7 photos!');
    expect(g.loading).toBe(false);
  });

  it('says so when the picker session cannot start or the import fails', async () => {
    backend = fakeBackend({
      'GET connections/2/google/picker/session': {
        status: 403,
        data: { error: 'scope missing' },
      },
      'POST connections/2/google/picker/process/s': { status: 500 },
    });
    const g = setup([google(2)]);
    await g.startPicker(2);
    expect(g.importMessage).toBe('Failed to start picker flow: scope missing');
    expect(g.loading).toBe(false);
    g.loading = true;
    await g.processPicker(2, 's');
    expect(g.importMessage).toBe('Error processing photos');
    expect(g.loading).toBe(false);
  });

  it('fetches the connections first when they were not loaded', async () => {
    backend = fakeBackend({
      'GET connections': { data: [] },
    });
    const g = setup([]);
    useConnectionsStore().loaded = false;
    await g.startPicker();
    expect(backend.calls('GET connections')).toHaveLength(1);
    expect(g.importMessage).toMatch(/Connect a Google account/);
  });
});
