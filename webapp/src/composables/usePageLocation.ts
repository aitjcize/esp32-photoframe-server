import { onMounted, onUnmounted, ref, watch } from 'vue';

export type PageTab = 'frames' | 'photos' | 'settings';

export interface PageLocation {
  tab: PageTab;
  // The photo source open in the Photos tab: 'gallery' or 'conn:<id>'.
  // Empty: all of them, as boxes.
  source: string;
  // From an old #gtab= link: a provider whose first connection is meant
  provider?: string;
  // A tab of the settings
  section?: 'urls';
}

const FRAMES: PageLocation = { tab: 'frames', source: '' };

// Anything else leads to them all
const sourceOr = (key = '') => (/^(gallery|conn:\d+)$/.test(key) ? key : '');

export function parsePageHash(hash: string): PageLocation {
  // The addresses of pictures were among the photo sources before
  if (/^#(photos\/|.*\b(src|gtab)=)url$/.test(hash)) {
    return { tab: 'settings', source: '', section: 'urls' };
  }
  const page = /^#(frames|settings|photos)(?:\/([\w:-]+))?$/.exec(hash);
  if (page) {
    const tab = page[1] as PageTab;
    return { tab, source: tab === 'photos' ? sourceOr(page[2]) : '' };
  }
  // Links from before there was a Photos tab
  const old = /[#&](src|gtab)=([\w:-]+)/.exec(hash);
  if (!old) return { ...FRAMES };
  const [, kind, key] = old;
  if (key === 'ai_generation') return { tab: 'settings', source: '' };
  if (kind === 'src' || key === 'gallery') {
    return { tab: 'photos', source: sourceOr(key) };
  }
  return { tab: 'photos', source: '', provider: key };
}

export const pageHash = (tab: PageTab, source: string) =>
  tab === 'photos' && source ? `#photos/${source}` : `#${tab}`;

// The tab and photo source shown, kept in the address so that a reload
// returns to them and the browser's Back leads out of a source.
export function usePageLocation() {
  const start = parsePageHash(window.location.hash);
  const tab = ref<PageTab>(start.tab);
  const source = ref(start.source);

  const follow = () => {
    const to = parsePageHash(window.location.hash);
    tab.value = to.tab;
    if (to.tab === 'photos') source.value = to.source;
  };
  watch([tab, source], () => {
    const to = pageHash(tab.value, source.value);
    const now = window.location.hash;
    // Nothing to go back to from the page as it was opened
    if (now !== to && (now || to !== '#frames')) window.location.hash = to;
  });
  onMounted(() => window.addEventListener('hashchange', follow));
  onUnmounted(() => window.removeEventListener('hashchange', follow));

  return { tab, source, provider: start.provider, section: start.section };
}
