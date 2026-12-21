// Collect published production package notices without rewriting their terms.
import {readFileSync, readdirSync, writeFileSync, mkdirSync} from 'node:fs';
import {resolve} from 'node:path';
const web = resolve(import.meta.dirname, '../web');
const lock = JSON.parse(readFileSync(resolve(web, 'package-lock.json'), 'utf8'));
const sections = [readFileSync(resolve(web, '../NOTICE'), 'utf8')];
for (const [name, pkg] of Object.entries(lock.packages)) {
  if (!name || pkg.dev) continue;
  const dir = resolve(web, name);
  const metadata = JSON.parse(readFileSync(resolve(dir, 'package.json'), 'utf8'));
  const files = readdirSync(dir).filter(n => /^(licen[cs]e|copying|notice)(\..*)?$/i.test(n));
  let notice;
  if (files.length) notice = files.map(n => readFileSync(resolve(dir, n), 'utf8')).join('\n');
  else {
    if (!metadata.license) throw Error(`Missing license declaration: ${name}`);
    const readme = readdirSync(dir).find(n => /^readme(\..*)?$/i.test(n));
    if (!readme) throw Error(`Missing upstream attribution: ${name}`);
    notice = `Published package has no standalone license file. Declared license: ${metadata.license}\n` +
      JSON.stringify({author: metadata.author, contributors: metadata.contributors, repository: metadata.repository}) +
      '\n' + readFileSync(resolve(dir, readme), 'utf8');
  }
  sections.push(`${name} ${pkg.version}\n${notice}`);
}
mkdirSync(resolve(web, 'static'), {recursive: true});
writeFileSync(resolve(web, 'static/license.txt'), readFileSync(resolve(web, '../LICENSE')));
writeFileSync(resolve(web, 'static/third-party-notices.txt'), sections.join('\n\n--------------------\n\n'));
