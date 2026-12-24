// Lists the translation keys the source code uses. Keys with a variable part
// come back with "*" in its place.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

const source = new URL('../src', import.meta.url).pathname;

export function usedKeys() {
  const keys = new Map();
  for (const entry of readdirSync(source, { recursive: true, withFileTypes: true })) {
    const path = join(entry.parentPath, entry.name);
    if (!/\.tsx?$/.test(entry.name) || /\.test\.tsx?$/.test(entry.name) || path.includes('/api/schema')) continue;
    const text = readFileSync(path, 'utf8');
    const patterns = [/\bt\(\s*'([\w.]+)'/g, /\bt\(\s*`([^`]+)`/g, /i18nKey="([\w.]+)"/g];
    for (const pattern of patterns) {
      for (const [, key] of text.matchAll(pattern)) keys.set(key.replace(/\$\{[^}]*(\{[^}]*\})?[^}]*\}/g, '*'), path.slice(source.length + 1));
    }
  }
  return keys;
}
