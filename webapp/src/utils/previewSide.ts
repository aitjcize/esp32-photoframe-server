import type { InjectionKey, Ref } from 'vue';

// Where a window with the room for it has the picture of a page, beside its
// settings. Null without that room.
export const PREVIEW_SIDE: InjectionKey<Ref<HTMLElement | null>> =
  Symbol('preview side');
