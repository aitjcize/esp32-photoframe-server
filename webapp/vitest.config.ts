import { defineConfig, mergeConfig } from 'vitest/config';
import viteConfig from './vite.config';

export default mergeConfig(
  viteConfig,
  defineConfig({
    test: {
      // jsdom for the component tests; the pure util tests run in it too.
      environment: 'jsdom',
      include: ['src/**/*.test.ts'],
      setupFiles: ['src/test/setup.ts'],
      // Vuetify ships its CSS as imports from its components; inlining it
      // lets Vite strip those in tests.
      server: { deps: { inline: ['vuetify'] } },
      restoreMocks: true,
      coverage: {
        provider: 'v8',
        all: true,
        include: ['src/**'],
        exclude: ['src/**/*.test.ts', 'src/test/**', 'src/vite-env.d.ts'],
        reporter: ['text-summary', 'text', 'json-summary', 'html', 'lcov'],
        reportsDirectory: 'coverage',
      },
    },
  })
);
