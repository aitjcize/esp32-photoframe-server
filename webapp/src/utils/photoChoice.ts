// A photo source as it is picked for a schedule, in the form a page has it.
import type { AiSettings, PhotoChoice } from '../api';
import { ORDERED_SOURCES, connectionIdOfKey } from './deviceSettings';
import type { ScheduleBindingDraft } from './schedules';
import { addressesIn } from './webAddresses';

// frame is what the frame has for what the binding leaves to it.
export const photoChoiceOf = (
  binding: ScheduleBindingDraft,
  source: string,
  frame?: { ai: AiSettings; addresses: string }
): PhotoChoice => {
  const ai = binding.ai ?? frame?.ai;
  return {
    source,
    ...(ORDERED_SOURCES.includes(source) && {
      connection_id: connectionIdOfKey(binding.key),
      album_ids: binding.album_ids ?? [],
      rotation_order: binding.rotation_order,
      collage: binding.collage,
    }),
    ...(source === 'ai_generation' &&
      ai && {
        ai_provider: ai.provider,
        ai_model: ai.model,
        ai_prompt: ai.prompt,
      }),
    ...(source === 'url_proxy' && {
      image_urls: addressesIn(binding.addresses ?? frame?.addresses ?? ''),
    }),
  };
};
