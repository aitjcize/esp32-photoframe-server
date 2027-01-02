import type { Device } from '../api';

// Where the picture a frame was sent last is, if there is one
export const pictureOf = (device: Device, token?: string | null) =>
  device.picture_at
    ? `api/devices/${device.id}/picture?${new URLSearchParams({
        at: device.picture_at,
        token: token || '',
      })}`
    : undefined;

// Width over height of its panel as it hangs
export const shapeOf = ({ width, height, orientation }: Device) => {
  if (!width || !height) return 5 / 3;
  const wide = Math.max(width, height) / Math.min(width, height);
  return orientation === 'portrait' ? 1 / wide : wide;
};
