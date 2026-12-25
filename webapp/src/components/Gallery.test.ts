import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import Gallery from './Gallery.vue';
import { useAuthStore } from '../stores/auth';
import { useGalleryStore } from '../stores/gallery';
import { useConnectionsStore } from '../stores/connections';
import { useFramePasswordPrompt } from '../composables/useFramePasswordPrompt';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;

beforeEach(() => {
  sessionStorage.clear();
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
  useFramePasswordPrompt().reset();
});

const photos = [
  { id: 1, thumbnail_url: 'api/gallery/thumbnail/1' },
  { id: 2, thumbnail_url: 'api/gallery/thumbnail/2?size=s' },
];

function galleryRoutes(over: Record<string, any> = {}) {
  return {
    'GET gallery/photos': { data: { photos, total: 2 } },
    'GET albums': {
      data: [
        { id: 10, name: 'Family', asset_count: 0 },
        { id: 11, name: 'Art', asset_count: 4 },
      ],
    },
    'GET connections': { data: [] },
    ...over,
  };
}

async function mountGallery(
  routes: Record<string, any>,
  setup: (pinia: any) => void = () => {}
) {
  backend = fakeBackend(routes);
  const pinia = freshPinia();
  useAuthStore().setToken('tok');
  setup(pinia);
  wrapper = mountWithVuetify(Gallery, { pinia });
  await flushPromises();
}

const card = (i: number) =>
  document.querySelectorAll('.photo-card')[i] as HTMLElement;

describe('Gallery', () => {
  it('shows the gallery photos and its albums, empty ones included', async () => {
    await mountGallery(galleryRoutes());
    // Named once, not "Gallery Gallery"
    expect(document.querySelector('h2')?.textContent?.trim()).toBe('Gallery');
    expect(bodyText()).toContain('2 photos total');
    expect(document.querySelectorAll('.photo-card')).toHaveLength(2);
    expect(bodyText()).toContain('Family(0)');
    expect(bodyText()).toContain('Art(4)');
    expect(backend.calls('GET albums')[0].query).toEqual({
      source: 'gallery',
      synced: 'true',
    });
  });

  it('has the album with the latest photo first', async () => {
    await mountGallery(
      galleryRoutes({
        'GET albums': {
          data: [
            { id: 1, name: 'Art', newest_photo_at: '2024-01-01T00:00:00Z' },
            { id: 2, name: 'Empty', newest_photo_at: null },
            { id: 3, name: 'Trips', newest_photo_at: '2026-01-01T00:00:00Z' },
          ],
        },
      })
    );
    expect(
      Array.from(document.querySelectorAll('.v-chip')).map((c) =>
        c.textContent?.trim()
      )
    ).toEqual(['All', 'Trips', 'Art', 'Empty']);
  });

  it('hides emptied albums of a synced source and shows its last sync error', async () => {
    await mountGallery(
      galleryRoutes({
        'GET connections/3/sync-status': {
          data: { running: false, last_error: 'album gone' },
        },
      }),
      () => {
        const conns = useConnectionsStore();
        conns.loaded = true;
        conns.connections = [
          {
            id: 3,
            source: 'immich',
            name: 'NAS',
            connected: true,
            enabled: true,
            config: {},
            created_at: '',
          },
        ];
        const g = useGalleryStore();
        g.source = 'immich';
        g.connectionId = 3;
      }
    );
    expect(bodyText()).toContain('NAS');
    expect(bodyText()).not.toContain('Family');
    expect(bodyText()).toContain('Art(4)');
    expect(bodyText()).toContain('Last sync failed: album gone');
    expect(backend.calls('GET albums')[0].query).toEqual({
      connection_id: '3',
      synced: 'true',
    });
    // Dismissed, it stays away until the error changes.
    await click(document.querySelector('.v-alert .v-alert__close button')!);
    expect(bodyText()).not.toContain('Last sync failed');
  });

  it("refreshes the connection's photo count once its sync finishes", async () => {
    let conns: ReturnType<typeof useConnectionsStore>;
    await mountGallery(
      galleryRoutes({
        'GET connections/3/sync-status': {
          data: { running: false, last_error: '' },
        },
        'GET connections/3/count': { data: { count: 42 } },
      }),
      () => {
        conns = useConnectionsStore();
        conns.loaded = true;
        conns.connections = [
          {
            id: 3,
            source: 'immich',
            name: 'NAS',
            connected: true,
            enabled: true,
            config: {},
            created_at: '',
          },
        ];
        conns.counts[3] = 0;
        const g = useGalleryStore();
        g.source = 'immich';
        g.connectionId = 3;
      }
    );
    // Nothing was syncing at mount: the count is left alone.
    expect(backend.calls('GET connections/3/count')).toHaveLength(0);
    // A sync started from the card, then finished.
    useGalleryStore().triggerRefresh();
    await flushPromises();
    expect(backend.calls('GET connections/3/count')).toHaveLength(1);
    expect(conns!.counts[3]).toBe(42);
  });

  it('filters by album chip and uploads into the selected album', async () => {
    await mountGallery(galleryRoutes({ 'POST gallery/upload': { data: {} } }));
    const chip = Array.from(document.querySelectorAll('.v-chip')).find((c) =>
      c.textContent?.includes('Art')
    ) as HTMLElement;
    await click(chip);
    expect(useGalleryStore().album).toBe(11);
    expect(findButton('Upload to Art')).toBeTruthy();
    const input = document.querySelector(
      'input[type="file"]'
    ) as HTMLInputElement;
    Object.defineProperty(input, 'files', {
      value: [new File(['x'], 'p.jpg', { type: 'image/jpeg' })],
      configurable: true,
    });
    input.dispatchEvent(new Event('change'));
    await flushPromises();
    const fd = backend.calls('POST gallery/upload')[0].body as FormData;
    expect(fd.get('album_id')).toBe('11');
    expect(bodyText()).toContain('Uploaded 1 photo.');
  });

  it('deletes a photo after confirming, with a token on its thumbnail', async () => {
    await mountGallery(
      galleryRoutes({ 'POST gallery/photos/delete': { data: {} } })
    );
    const del = card(1).querySelector('button[title="Delete photo"]')!;
    await click(del);
    const thumb = document.querySelector('.confirm-thumb') as HTMLImageElement;
    expect(thumb.getAttribute('src')).toBe(
      'api/gallery/thumbnail/2?size=s&token=tok'
    );
    await click(findButton('Delete'));
    expect(backend.calls('POST gallery/photos/delete')[0].body).toEqual({
      ids: [2],
    });
    // The push dialog did not open from the delete click.
    expect(bodyText()).not.toContain('Push to Device');
  });

  it('moves a photo to another album', async () => {
    await mountGallery(
      galleryRoutes({ 'PUT gallery/photos/album': { data: {} } })
    );
    await click(card(0).querySelector('button[title="Move to album"]')!);
    await click(inputByLabel('Family'));
    await click(findButton('Move'));
    expect(backend.calls('PUT gallery/photos/album')[0].body).toEqual({
      ids: [1],
      album_id: 10,
    });
  });

  describe('selecting photos', () => {
    const page = (n: number) => ({
      data: {
        photos: [n * 2 - 1, n * 2].map((id) => ({
          id,
          thumbnail_url: `t/${id}`,
        })),
        total: 60,
      },
    });
    const start = async (over: Record<string, any> = {}) => {
      await mountGallery(
        galleryRoutes({
          'GET gallery/photos': (req: any) => page(+req.query.offset / 48 + 1),
          'PUT gallery/photos/album': { data: {} },
          'POST gallery/photos/delete': { data: {} },
          ...over,
        })
      );
      await click(findButton('Select'));
    };

    it('moves those of several pages at once', async () => {
      await start();
      expect(findButton('Move to album').disabled).toBe(true);
      await click(card(0));
      expect(bodyText()).not.toContain('Push to Device');
      const g = useGalleryStore();
      g.page = 2;
      await g.fetchPhotos();
      await flushPromises();
      await click(findButton('Select all on this page'));
      expect(bodyText()).toContain('3 selected');
      await click(findButton('Move to album'));
      expect(bodyText()).toContain('Move 3 photos to album');
      await click(inputByLabel('Family'));
      await click(findButton('Move'));
      expect(backend.calls('PUT gallery/photos/album')[0].body).toEqual({
        ids: [1, 3, 4],
        album_id: 10,
      });
      expect(bodyText()).not.toContain('selected');
    });

    it('deletes them after confirming, and keeps them when that fails', async () => {
      await start({
        'POST gallery/photos/delete': { status: 500, data: { error: 'busy' } },
      });
      await click(document.querySelector('[aria-label="Select photo"]')!);
      await click(card(1));
      await click(findButton('Delete'));
      expect(bodyText()).toContain('Delete 2 photos?');
      await click(findButton('Delete', '.v-dialog'));
      expect(backend.calls('POST gallery/photos/delete')[0].body).toEqual({
        ids: [1, 2],
      });
      expect(bodyText()).toContain('Failed to delete: busy');
      expect(bodyText()).toContain('2 selected');
    });

    it('ends when something else is viewed', async () => {
      await start();
      await click(card(0));
      useGalleryStore().setAlbum(10);
      await flushPromises();
      expect(bodyText()).not.toContain('selected');
      // Or photos were deleted elsewhere on the page
      await click(findButton('Select'));
      expect(bodyText()).toContain('0 selected');
      useGalleryStore().triggerRefresh();
      await flushPromises();
      expect(bodyText()).not.toContain('selected');
    });
  });

  it('pushes to the only device and remembers it for the session', async () => {
    await mountGallery(
      galleryRoutes({
        'GET devices': { data: [{ id: 7, name: 'Kitchen', host: 'k.local' }] },
        'POST devices/7/push': { data: {} },
      })
    );
    await click(card(0));
    expect(bodyText()).toContain('Kitchen (k.local)');
    await click(findButton('Push'));
    expect(backend.calls('POST devices/7/push')[0].body).toEqual({
      image_id: 1,
    });
    expect(sessionStorage.getItem('photoframe_preferred_device')).toBe('7');
    expect(bodyText()).toContain('Image pushed to device successfully');
  });

  it('selects none of several when the remembered device is gone', async () => {
    sessionStorage.setItem('photoframe_preferred_device', '9');
    await mountGallery(
      galleryRoutes({
        'GET devices': {
          data: [
            { id: 7, name: 'Kitchen', host: 'k.local' },
            { id: 8, name: 'Hall', host: 'h.local' },
          ],
        },
      })
    );
    await click(card(0));
    expect(findButton('Push').hasAttribute('disabled')).toBe(true);
  });

  it('preselects the remembered device among several and shows push errors', async () => {
    sessionStorage.setItem('photoframe_preferred_device', '8');
    await mountGallery(
      galleryRoutes({
        'GET devices': {
          data: [
            { id: 7, name: 'Kitchen', host: 'k.local' },
            { id: 8, name: 'Hall', host: 'h.local' },
          ],
        },
        'POST devices/8/push': {
          status: 502,
          data: { error: 'device offline' },
        },
      })
    );
    await click(card(1));
    await click(findButton('Push'));
    expect(backend.calls('POST devices/8/push')[0].body).toEqual({
      image_id: 2,
    });
    expect(bodyText()).toContain('device offline');
  });

  it('asks for the frame password on a refusal and pushes again once stored', async () => {
    let refused = true;
    await mountGallery(
      galleryRoutes({
        'GET devices': () => ({
          data: [
            { id: 7, name: 'Kitchen', host: 'k.local', auth_required: refused },
          ],
        }),
        'POST devices/7/push': () =>
          refused
            ? {
                status: 409,
                data: { code: 'frame_auth_required', error: 'refused' },
              }
            : { data: {} },
        'PUT devices/7/http-password': () => {
          refused = false;
          return {
            data: {
              http_password_set: true,
              verified: true,
              auth_required: false,
              auth_failed_at: null,
            },
          };
        },
      })
    );
    await click(card(0));
    await click(findButton('Push'));
    const prompt = useFramePasswordPrompt();
    expect(prompt.state.show).toBe(true);
    expect(prompt.state.device?.id).toBe(7);
    prompt.state.password = 'frame-pw';
    await prompt.save();
    await flushPromises();
    expect(backend.calls('POST devices/7/push')).toHaveLength(2);
    expect(bodyText()).toContain('Image pushed to device successfully');
  });

  it('says when there is no device to push to', async () => {
    await mountGallery(galleryRoutes({ 'GET devices': { data: [] } }));
    await click(card(0));
    expect(bodyText()).toContain('No frames yet.');
    expect(findButton('Push').disabled).toBe(true);
  });
});
