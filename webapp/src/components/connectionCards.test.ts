import { describe, it, expect } from 'vitest';
import { cardComponentFor } from './connectionCards';
import ConnectionCard from './ConnectionCard.vue';
import GoogleConnectionCard from './GoogleConnectionCard.vue';
import TopicConnectionCard from './TopicConnectionCard.vue';

describe('cardComponentFor', () => {
  it.each([
    ['google_photos', GoogleConnectionCard],
    ['unsplash', TopicConnectionCard],
    ['pexels', TopicConnectionCard],
    ['immich', ConnectionCard],
    ['synology_photos', ConnectionCard],
  ])('%s is configured by its own card', (source, card) => {
    expect(cardComponentFor(source)).toBe(card);
  });
});
