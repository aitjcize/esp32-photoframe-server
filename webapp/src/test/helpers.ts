import {
  mount,
  flushPromises,
  type ComponentMountingOptions,
} from '@vue/test-utils';
import { createPinia, setActivePinia, type Pinia } from 'pinia';
import { createVuetify } from 'vuetify';
import * as components from 'vuetify/components';
import * as directives from 'vuetify/directives';
import type {
  AxiosAdapter,
  AxiosResponse,
  InternalAxiosRequestConfig,
} from 'axios';
import { api } from '../api';

export { flushPromises };

// A request the fake backend saw: method, path (no base, no query), the
// parsed query and the JSON body (or the FormData).
export interface SeenRequest {
  method: string;
  path: string;
  query: Record<string, string>;
  body: any;
  headers: Record<string, any>;
}

type Reply =
  | { status?: number; data?: any; headers?: Record<string, string> }
  | ((req: SeenRequest) =>
      | { status?: number; data?: any; headers?: Record<string, string> }
      | Promise<{
          status?: number;
          data?: any;
          headers?: Record<string, string>;
        }>);

// A route key is "METHOD path", the path relative to the API base with no
// leading slash, e.g. "GET devices" or "POST connections/3/test". A trailing
// "*" matches any suffix.
export type Routes = Record<string, Reply>;

// fakeBackend swaps the real axios instance's adapter for an in-memory
// router, so the code under test runs through the real interceptors and
// request building. Unknown routes answer 404 and are recorded, so a test
// can tell what was asked for.
export function fakeBackend(routes: Routes = {}) {
  const seen: SeenRequest[] = [];
  const table: Routes = { ...routes };

  const match = (method: string, path: string): Reply | undefined => {
    const key = `${method} ${path}`;
    if (key in table) return table[key];
    for (const [k, v] of Object.entries(table)) {
      if (k.endsWith('*') && key.startsWith(k.slice(0, -1))) return v;
    }
    return undefined;
  };

  const adapter: AxiosAdapter = async (config: InternalAxiosRequestConfig) => {
    const raw = config.url || '';
    const [pathPart, queryPart = ''] = raw.split('?');
    const path = pathPart.replace(/^\/+/, '');
    const query: Record<string, string> = {};
    new URLSearchParams(queryPart).forEach((v, k) => (query[k] = v));
    for (const [k, v] of Object.entries(config.params || {})) {
      query[k] = String(v);
    }
    let body: any = config.data;
    if (typeof body === 'string') {
      try {
        body = JSON.parse(body);
      } catch {
        // leave as is
      }
    }
    const method = (config.method || 'get').toUpperCase();
    const req: SeenRequest = {
      method,
      path,
      query,
      body,
      headers: { ...(config.headers as any) },
    };
    seen.push(req);
    const reply = match(method, path);
    const out =
      reply === undefined
        ? { status: 404, data: { error: `no route for ${method} ${path}` } }
        : typeof reply === 'function'
          ? await reply(req)
          : reply;
    const response: AxiosResponse = {
      data: out.data,
      status: out.status ?? 200,
      statusText: '',
      headers: out.headers ?? {},
      config,
      request: {},
    };
    const ok = config.validateStatus
      ? config.validateStatus(response.status)
      : response.status < 400;
    if (ok) return response;
    const err: any = new Error(
      `Request failed with status code ${response.status}`
    );
    err.response = response;
    err.config = config;
    err.isAxiosError = true;
    throw err;
  };

  const previous = api.defaults.adapter;
  api.defaults.adapter = adapter;

  return {
    seen,
    routes: table,
    // The requests made to one route key ("METHOD path").
    calls(key: string) {
      const [m, p] = key.split(' ');
      return seen.filter((r) => r.method === m && r.path === p);
    },
    restore() {
      api.defaults.adapter = previous;
    },
  };
}

export function freshPinia(): Pinia {
  const pinia = createPinia();
  setActivePinia(pinia);
  return pinia;
}

// mountWithVuetify mounts a component with Vuetify and the active Pinia,
// attached to the document so teleported overlays (dialogs, menus) render
// where the test can find them.
export function mountWithVuetify<T>(
  component: T,
  options: ComponentMountingOptions<T> & { pinia?: Pinia } = {} as any
) {
  const vuetify = createVuetify({ components, directives });
  const pinia = options.pinia ?? freshPinia();
  const { global = {}, ...rest } = options as any;
  return mount(component as any, {
    attachTo: document.body,
    ...rest,
    global: {
      ...global,
      plugins: [vuetify, pinia, ...(global.plugins || [])],
    },
  });
}

// The text of everything rendered into the document, overlays included.
export const bodyText = () => document.body.textContent || '';

// Finds a button by its visible text, anywhere in the document or within
// the elements matching `within` (e.g. '.v-dialog').
export function findButton(
  text: string | RegExp,
  within?: string
): HTMLButtonElement {
  const scopes = within
    ? Array.from(document.querySelectorAll(within))
    : [document];
  const buttons = scopes.flatMap((s) =>
    Array.from(s.querySelectorAll('button'))
  );
  const found = buttons.find((b) =>
    typeof text === 'string'
      ? (b.textContent || '').trim() === text
      : text.test(b.textContent || '')
  );
  if (!found) {
    throw new Error(
      `no button ${text}; have: ${buttons.map((b) => (b.textContent || '').trim()).join(' | ')}`
    );
  }
  return found as HTMLButtonElement;
}

// The <input> of a Vuetify field by its label text.
export function inputByLabel(label: string): HTMLInputElement {
  const labels = Array.from(document.querySelectorAll('label'));
  const l = labels.find((x) => (x.textContent || '').trim() === label);
  if (!l) {
    throw new Error(
      `no field "${label}"; have: ${labels.map((x) => (x.textContent || '').trim()).join(' | ')}`
    );
  }
  // A label tied to its input (checkboxes, radios) names it exactly; a
  // text field's floating label sits next to its input.
  const forId = l.getAttribute('for');
  const tied = forId ? document.getElementById(forId) : null;
  if (tied && /^(INPUT|TEXTAREA)$/.test(tied.tagName)) {
    return tied as HTMLInputElement;
  }
  const field =
    l.closest('.v-input') || l.closest('.v-field') || l.parentElement!;
  const input = field.querySelector(
    'input, textarea'
  ) as HTMLInputElement | null;
  if (!input) throw new Error(`field "${label}" has no input`);
  return input;
}

// Types into a native input and lets Vue's v-model see it.
export async function typeInto(
  input: HTMLInputElement | HTMLTextAreaElement,
  value: string
) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  await flushPromises();
}

export async function click(el: Element) {
  (el as HTMLElement).click();
  await flushPromises();
}
