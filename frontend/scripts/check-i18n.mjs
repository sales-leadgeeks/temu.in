// Fails when a text is missing in one of the languages, when the code uses a
// key that does not exist, when a key is no longer used, or when the server can
// answer with an error code that has no text.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { usedKeys } from './used-keys.mjs';

const root = new URL('..', import.meta.url).pathname;
const read = (language) => JSON.parse(readFileSync(join(root, 'src/locales', `${language}.json`), 'utf8'));

function flatten(node, prefix = '', out = new Map()) {
  for (const [key, value] of Object.entries(node)) {
    const path = prefix ? `${prefix}.${key}` : key;
    if (value !== null && typeof value === 'object' && !Array.isArray(value)) flatten(value, path, out);
    else out.set(path, value);
  }
  return out;
}

const plural = /_(zero|one|two|few|many|other)$/;
const texts = { id: flatten(read('id')), en: flatten(read('en')) };
const names = Object.fromEntries(Object.entries(texts).map(([l, map]) => [l, new Set([...map.keys()].map((k) => k.replace(plural, '')))]));
const problems = [];

for (const [language, other] of [['id', 'en'], ['en', 'id']]) {
  for (const key of names[language]) if (!names[other].has(key)) problems.push(`${key} exists in ${language} but not in ${other}`);
  for (const [key, value] of texts[language]) {
    if (value === '' || (Array.isArray(value) && value.length === 0)) problems.push(`${key} is empty in ${language}`);
    if (plural.test(key)) continue;
    // A placeholder missing in one language would show up as a gap.
    const placeholders = (text) => (typeof text === 'string' ? [...text.matchAll(/\{\{(\w+)\}\}|<(\w+)>/g)].map((m) => m[1] ?? m[2]) : []).sort().join();
    if (texts[other].has(key) && placeholders(value) !== placeholders(texts[other].get(key))) problems.push(`${key} has other placeholders in ${other}`);
  }
  const categories = new Intl.PluralRules(language).resolvedOptions().pluralCategories;
  for (const key of texts[language].keys()) {
    if (!plural.test(key)) continue;
    for (const c of categories) if (!texts[language].has(key.replace(plural, `_${c}`))) problems.push(`${key.replace(plural, '')} has no form "${c}" in ${language}`);
  }
}

const used = usedKeys();
const patterns = [];
for (const [key, file] of used) {
  if (!key.includes('*')) {
    if (!names.id.has(key)) problems.push(`${file} uses ${key}, which does not exist`);
    continue;
  }
  const pattern = new RegExp(`^${key.replaceAll('.', '\\.').replaceAll('*', '[^.]+')}$`);
  patterns.push(pattern);
  if (![...names.id].some((name) => pattern.test(name))) problems.push(`${file} uses ${key}, which matches nothing`);
}
for (const key of names.id) if (!used.has(key) && !patterns.some((p) => p.test(key))) problems.push(`${key} is never used`);

// Error codes of the API.
const backend = join(root, '../backend/internal');
for (const entry of readdirSync(backend, { recursive: true, withFileTypes: true })) {
  if (!entry.name.endsWith('.go') || entry.name.endsWith('_test.go')) continue;
  const source = readFileSync(join(entry.parentPath, entry.name), 'utf8');
  for (const [, code] of source.matchAll(/\bNew\((?:http\.Status\w+|\d{3}), "(\w+)"/g)) {
    if (!names.id.has(`errors.${code}`)) problems.push(`the API answers "${code}" (${entry.name}), which has no text`);
  }
}

if (problems.length) {
  console.error(problems.sort().join('\n'));
  process.exit(1);
}
console.log(`translations: ${names.id.size} texts in both languages`);
