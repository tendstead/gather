// Local additive localization patch for the MIT-licensed published @tendstead/ui 0.1.1.
// Keep this version-checked and idempotent until a published release exposes shell labels.
import { readFileSync, writeFileSync } from 'node:fs';
const base = new URL('../node_modules/@tendstead/ui/', import.meta.url);
if (JSON.parse(readFileSync(new URL('package.json', base), 'utf8')).version !== '0.1.1')
  throw new Error('Review Gather shell localization patch for the new UI version.');
const labels = {
  menu: 'Menu',
  allDestinations: 'All destinations',
  closeMenu: 'Close menu',
  skipToContent: 'Skip to content',
  applicationSidebar: 'Application sidebar',
  mainNavigation: 'Main navigation',
  mobileNavigation: 'Mobile navigation',
  allNavigation: 'All navigation',
  connectedServices: 'Connected services',
  sidebarNote: 'A little more in order.'
};
const app = new URL('dist/AppShell.svelte', base);
let source = readFileSync(app, 'utf8');
if (!source.includes('gather-shell-labels')) {
  source = source.replace(
    'pageActions, account }:AppShellProps',
    'pageActions, account, labels={} }:AppShellProps'
  );
  source = source.replace(
    'const uid=$props.id();',
    `// gather-shell-labels\n  const shellLabels=$derived({...${JSON.stringify(labels)},...labels});\n  const uid=$props.id();`
  );
  for (const [key, value] of Object.entries(labels)) {
    source = source
      .replaceAll(`aria-label="${value}"`, `aria-label={shellLabels.${key}}`)
      .replaceAll(`>${value}<`, `>{shellLabels.${key}}<`);
  }
  writeFileSync(app, source);
  const types = new URL('dist/types.d.ts', base);
  let declarations = readFileSync(types, 'utf8');
  declarations = declarations.replace(
    'export interface AppShellProps {',
    `export interface AppShellProps {\n    labels?: Partial<Record<${Object.keys(labels)
      .map((key) => JSON.stringify(key))
      .join('|')},string>>;`
  );
  writeFileSync(types, declarations);
}
