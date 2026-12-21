import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {readFileSync} from 'node:fs';

const base = process.env.BASE_URL;
assert(base === 'http://app:8080' || base === 'http://restore-app:8080', 'Recovery uses fixture services only');
let user;
async function api(path, body) {
  const response = await fetch(base + '/api' + path, {
    method: body === undefined ? 'GET' : 'POST',
    headers: {'Content-Type': 'application/json', 'X-Gather-Request': '1', ...(user ? {'X-Gather-User': user} : {})},
    body: body === undefined ? undefined : JSON.stringify(body)
  });
  assert(response.ok, `${path}: ${response.status} ${await response.clone().text()}`);
  return response.json();
}
async function poll(fn) {
  const deadline = Date.now() + 90000;
  while (Date.now() < deadline) {
    const result = await fn();
    if (result) return result;
    await new Promise(resolve => setTimeout(resolve, 200));
  }
  throw Error('Fixture state did not settle within 90 seconds');
}
async function capture() {
  const state = await api('/state');
  const snapshot = {};
  for (const field of ['users', 'recipes', 'subscriptions', 'inbox', 'jobs', 'files', 'notifications'])
    snapshot[field] = [...(state[field] || [])].sort((a,b) => a.id.localeCompare(b.id));
  const hashes = {};
  for (const file of snapshot.files.filter(file => file.status === 'present')) {
    const response = await fetch(`${base}/api/files/${file.id}/download?user=${encodeURIComponent(user)}`);
    assert(response.ok);
    hashes[file.id] = createHash('sha256').update(Buffer.from(await response.arrayBuffer())).digest('hex');
  }
  return {snapshot, hashes};
}
const mode = process.argv[2];
if (mode === 'seed') {
  user = (await api('/users', {name:'Recovery fixture'})).id;
  const state = await api('/state');
  const recipe = state.recipes.find(recipe => recipe.mode === 'audio');
  assert(recipe, 'Starter Music recipe');
  for (const identity of ['recovery-present', 'recovery-missing']) {
    await api('/jobs', {urls:[`https://www.youtube.com/watch?v=${identity}`], recipe_id:recipe.id, mode:'archive', keep:true});
  }
  const completed = await poll(async () => {
    const state = await api('/state');
    const failed = state.jobs.find(job => job.state === 'failed');
    assert(!failed, failed?.error);
    return state.jobs.length === 2 && state.jobs.every(job => job.state === 'completed') && state;
  });
  const missing = completed.files.find(file => file.source_url?.includes('recovery-missing'));
  assert(missing, 'Downloaded registered missing fixture');
  process.stdout.write(JSON.stringify({user, missing_id:missing.id, missing_path:missing.path}));
} else if (mode === 'capture') {
  const seed = JSON.parse(readFileSync(0, 'utf8'));
  user = seed.user;
  await api('/library/scan', {});
  await poll(async () => (await api('/state')).files.find(file => file.id === seed.missing_id)?.status === 'missing');
  process.stdout.write(JSON.stringify({user, ...await capture()}));
} else if (mode === 'verify') {
  const expected = JSON.parse(readFileSync(0, 'utf8'));
  user = expected.user;
  await api('/library/scan', {});
  // Give startup/reconciliation workers time to expose accidental redownloads.
  await new Promise(resolve => setTimeout(resolve, 1500));
  assert.deepEqual(await capture(), {snapshot:expected.snapshot, hashes:expected.hashes});
  console.log('Restored profiles, recipes, jobs, notifications, present bytes and missing records match; no replacement jobs appeared.');
} else throw Error('Use seed, capture or verify');
