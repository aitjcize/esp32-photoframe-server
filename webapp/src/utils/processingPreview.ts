// What a frame's panel makes of a photo, worked out in the browser with the
// converter the server runs. Kept in line with MapProcessingSettings in the
// backend's processor.go.
import {
  SPECTRA6,
  makeGrayscale,
  processImage,
} from '@aitjcize/epaper-image-convert';
import { cropPosition } from '../api';
import { isGrayscaleDisplay } from './deviceSettings';

export type GrayCalibration = {
  black_y: number;
  white_y: number;
  gamma: number;
};
export type Panel = {
  displayType?: string;
  width?: number;
  height?: number;
  orientation?: string;
  // The colors, or the grays, measured on it
  colors: Record<string, { r: number; g: number; b: number }>;
  grays: GrayCalibration;
};

// A large panel takes seconds, for detail the dialog doesn't show
const LONG_SIDE = 800;

// The panel's size as it hangs, scaled down to what is worth previewing.
export const previewSize = ({
  width,
  height,
  orientation,
}: Pick<Panel, 'width' | 'height' | 'orientation'>) => {
  const w = width || 800;
  const h = height || 480;
  const long = Math.max(w, h);
  const scale = Math.min(1, LONG_SIDE / long);
  const wide = Math.round(long * scale);
  const narrow = Math.round(Math.min(w, h) * scale);
  // An unknown orientation is the panel's own, as for the converter
  const upright = orientation ? orientation === 'portrait' : h > w;
  return upright
    ? { width: narrow, height: wide }
    : { width: wide, height: narrow };
};

// A number, also while its field is being typed in
const num = (v: unknown, fallback: number) =>
  typeof v === 'number' && isFinite(v) ? v : fallback;

export const previewOptions = (panel: Panel, settings: Record<string, any>) => {
  const { displayType = '', colors, grays } = panel;
  const { scaleMode, backgroundColor, ...params } = settings;
  const { width, height } = previewSize(panel);
  const levels = { gc4: 4, bw: 2 }[displayType] ?? 16;
  const byte = (v: unknown) => Math.min(255, Math.max(0, num(v, 0)));
  // It dithers what it is sent on its own, which can't be shown here
  const onDevice = displayType === 'skip-dithering';
  return {
    displayWidth: width,
    displayHeight: height,
    scaleMode,
    backgroundColor,
    palette: isGrayscaleDisplay(displayType)
      ? makeGrayscale({
          levels,
          blackY: num(grays.black_y, 0.009),
          whiteY: num(grays.white_y, 0.65),
          gamma: num(grays.gamma, 1.42),
        })
      : onDevice
        ? SPECTRA6
        : {
            ...SPECTRA6,
            perceived: Object.fromEntries(
              Object.entries(colors).map(([name, { r, g, b }]) => [
                name,
                { r: byte(r), g: byte(g), b: byte(b) },
              ])
            ),
          },
    params: onDevice ? { ...params, compressDynamicRange: false } : params,
    skipDithering: onDevice,
    usePerceivedOutput: !onDevice,
  };
};

// Both the photo as it is laid out and what the panel shows of it.
export const renderPreview = (
  photo: HTMLCanvasElement,
  panel: Panel,
  settings: Record<string, any>
): { canvas: HTMLCanvasElement; originalCanvas: HTMLCanvasElement } =>
  processImage(photo, previewOptions(panel, settings));

// Decoded, upright, and no larger than a preview needs.
export const decodePhoto = async (file: Blob): Promise<HTMLCanvasElement> => {
  const bitmap = await createImageBitmap(file);
  const scale = Math.min(1, 1600 / Math.max(bitmap.width, bitmap.height));
  const canvas = document.createElement('canvas');
  canvas.width = Math.max(1, Math.round(bitmap.width * scale));
  canvas.height = Math.max(1, Math.round(bitmap.height * scale));
  const ctx = canvas.getContext('2d')!;
  // Nothing shows through a panel
  ctx.fillStyle = '#fff';
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  ctx.imageSmoothingQuality = 'high';
  ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  bitmap.close();
  return canvas;
};

// A JPEG in base64 of a photo, no larger than that.
export const jpegOf = (
  photo: HTMLCanvasElement | HTMLImageElement,
  largest: number
): string => {
  const [w, h] =
    photo instanceof HTMLImageElement
      ? [photo.naturalWidth, photo.naturalHeight]
      : [photo.width, photo.height];
  const scale = Math.min(1, largest / Math.max(w, h));
  const small = document.createElement('canvas');
  small.width = Math.max(1, Math.round(w * scale));
  small.height = Math.max(1, Math.round(h * scale));
  small.getContext('2d')?.drawImage(photo, 0, 0, small.width, small.height);
  return small.toDataURL('image/jpeg', 0.9).split(',')[1] ?? '';
};

// Where cover crops a photo to the shape of width × height: the server finds
// the faces, in a small copy it doesn't keep.
export const cropAround = (
  photo: HTMLCanvasElement | HTMLImageElement,
  { width, height }: { width: number; height: number }
): Promise<{ x: number; y: number }> =>
  cropPosition(jpegOf(photo, 640), width, height);

// A photo cropped to the shape of width × height at position: the share of
// what is cut off that is cut off at the left and at the top.
export const cropTo = (
  photo: HTMLCanvasElement,
  { width, height }: { width: number; height: number },
  position: { x: number; y: number }
): HTMLCanvasElement => {
  const scale = Math.min(photo.width / width, photo.height / height);
  const canvas = document.createElement('canvas');
  canvas.width = Math.max(1, Math.round(width * scale));
  canvas.height = Math.max(1, Math.round(height * scale));
  canvas
    .getContext('2d')
    ?.drawImage(
      photo,
      Math.round((canvas.width - photo.width) * position.x),
      Math.round((canvas.height - photo.height) * position.y)
    );
  return canvas;
};
