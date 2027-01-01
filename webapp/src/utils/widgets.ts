import type { Widget, WidgetOrigin } from '../api';

// Where a widget is from, in words. Nobody has looked at those of others.
export const originOf = (origin: WidgetOrigin): string =>
  ({
    github: 'From GitHub, not reviewed',
    zip: 'From a zip, not reviewed',
    copy: 'Yours',
    agent: 'Made by your AI agent, not reviewed',
    folder: 'From a folder on the server, not reviewed',
  })[origin.from];

// As in an address, with its slashes
const inAddress = (path: string) =>
  path.split('/').map(encodeURIComponent).join('/');

export const sourceLink = ({ repo, folder, commit }: WidgetOrigin): string =>
  repo
    ? `https://github.com/${repo}/tree/${commit}${folder ? `/${inAddress(folder)}` : ''}`
    : '';

// The address it was installed from: a folder is always there with its branch
export const addressOf = ({ repo, ref, folder }: WidgetOrigin): string =>
  [
    'https://github.com',
    repo,
    ...(ref ? ['tree', inAddress(ref)] : []),
    inAddress(folder ?? ''),
  ]
    .filter(Boolean)
    .join('/');

// The end of the ID of a copy: small letters, digits and dashes
export const idFrom = (name: string): string =>
  name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');

// Of what an update wants to see, what the one installed doesn't
export const newlyRead = (now: string[], before: string[] = []): string[] =>
  now.filter((what) => !before.includes(what));

export const canCopy = (widget: Widget): boolean => widget.id !== 'core/photo';
