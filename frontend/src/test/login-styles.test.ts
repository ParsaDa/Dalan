import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, test } from 'vitest';

const dir = resolve(process.cwd(), 'src/styles/dalan');
const blocks = (file: string) =>
  [...readFileSync(resolve(dir, file), 'utf8').matchAll(/^\.dl \.([a-z-]+) \{/gm)].map((m) => m[1]);

// All the sheets load together: the Tunnels page once used the sign-in page's class and gave its arches a scrollbar.
test('no other page styles the parts of the sign-in page', () => {
  const own = new Set(blocks('corridor.css'));
  expect(own.has('arches')).toBe(true);
  const shared = readdirSync(dir)
    .filter((file) => file.endsWith('.css') && file !== 'corridor.css')
    .flatMap((file) =>
      blocks(file)
        .filter((name) => own.has(name))
        .map((name) => `${file} .${name}`),
    );
  expect(shared).toEqual([]);
});
