import { onMounted, onUnmounted, ref, watch } from 'vue';

export type PageTab = 'frames' | 'photos' | 'pages' | 'create' | 'settings';

export interface PageLocation {
  tab: PageTab;
  // The photo source open in the Photos tab: 'gallery' or 'conn:<id>'.
  // Empty: all of them, as boxes.
  source: string;
  // The frame open in the Frames tab; none: all of them
  frame?: number;
  // From an old #gtab= link: a provider whose first connection is meant
  provider?: string;
}

const FRAMES: PageLocation = { tab: 'frames', source: '' };

// Anything else leads to them all
const sourceOr = (key = '') => (/^(gallery|conn:\d+)$/.test(key) ? key : '');

export function parsePageHash(hash: string): PageLocation {
  const page = /^#(frames|settings|pages|create|photos)(?:\/([\w:-]+))?$/.exec(
    hash
  );
  if (page) {
    const tab = page[1] as PageTab;
    const frame = tab === 'frames' && /^\d+$/.test(page[2] ?? '') && +page[2];
    return {
      tab,
      source: tab === 'photos' ? sourceOr(page[2]) : '',
      ...(frame && { frame }),
    };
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

export const pageHash = (tab: PageTab, source: string, frame?: number) => {
  const open = { photos: source, frames: frame }[tab as 'photos' | 'frames'];
  return open ? `#${tab}/${open}` : `#${tab}`;
};

// The tab and the photo source or frame shown, kept in the address so that a
// reload returns to them and the browser's Back leads out of a source.
// mayLeave is asked before the browser leads out of an open frame.
export function usePageLocation(mayLeave?: () => Promise<boolean>) {
  const start = parsePageHash(window.location.hash);
  const tab = ref<PageTab>(start.tab);
  const source = ref(start.source);
  const frame = ref(start.frame);

  const follow = async () => {
    const to = parsePageHash(window.location.hash);
    if (
      mayLeave &&
      frame.value &&
      to.tab === 'frames' &&
      to.frame !== frame.value &&
      !(await mayLeave())
    ) {
      tab.value = 'frames';
      window.location.hash = pageHash('frames', '', frame.value);
      return;
    }
    tab.value = to.tab;
    if (to.tab === 'photos') source.value = to.source;
    if (to.tab === 'frames') frame.value = to.frame;
  };
  watch([tab, source, frame], () => {
    const to = pageHash(tab.value, source.value, frame.value);
    const now = window.location.hash;
    // Nothing to go back to from the page as it was opened
    if (now !== to && (now || to !== '#frames')) window.location.hash = to;
  });
  onMounted(() => window.addEventListener('hashchange', follow));
  onUnmounted(() => window.removeEventListener('hashchange', follow));

  return { tab, source, frame, provider: start.provider };
}
