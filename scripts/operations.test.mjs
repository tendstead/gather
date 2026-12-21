import {test} from 'node:test';
import assert from 'node:assert/strict';
import {mkdtempSync, writeFileSync, readFileSync, rmSync, chmodSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join, resolve} from 'node:path';
import {spawnSync} from 'node:child_process';

for (const mode of ['service', 'e2e']) {
  for (const fail of [false, true]) {
    test(`${mode} fixture ${fail ? 'failure' : 'success'} cleans its own project`, () => {
      const dir = mkdtempSync(join(tmpdir(), 'gather-operations-'));
      try {
        const log = join(dir, 'calls');
        const docker = join(dir, 'docker');
        writeFileSync(docker, `#!/bin/sh\nprintf '%s\n' "$*" >> "$FIXTURE_LOG"\ncase "$*" in *' run --rm '*) [ "$FIXTURE_FAIL" = false ] || exit 42 ;; esac\n`);
        chmodSync(docker, 0o755);
        const result = spawnSync('sh', [resolve(import.meta.dirname, 'test-containers.sh'), mode], {
          env: {...process.env, PATH: dir + ':' + process.env.PATH, FIXTURE_LOG: log,
            FIXTURE_FAIL: String(fail), COMPOSE_PROJECT_NAME: 'production', DATABASE_URL: 'production'},
          encoding: 'utf8'
        });
        assert.equal(result.status, fail ? 42 : 0, result.stderr);
        const calls = readFileSync(log, 'utf8').trim().split('\n');
        assert(calls.every(line => line.startsWith('compose --env-file /dev/null -p gather-test-')));
        const projects = calls.map(line => line.match(/ -p ([^ ]+)/)[1]);
        assert.equal(new Set(projects).size, 1);
        assert(!calls.some(line => line.includes('production')));
        assert.match(calls.at(-1), /down -v --remove-orphans$/);
      } finally { rmSync(dir, {recursive: true, force: true}); }
    });
  }
}
test('invalid fixture modes cannot invoke Docker', () => {
  const result = spawnSync('sh', [resolve(import.meta.dirname, 'test-containers.sh'), 'production'], {encoding:'utf8'});
  assert.equal(result.status, 2);
  assert.match(result.stderr, /Invalid fixture mode/);
});

test('recovery build failure preserves status and destroys only its isolated project', () => {
  const dir = mkdtempSync(join(tmpdir(), 'gather-recovery-cleanup-'));
  try {
    const log = join(dir, 'calls');
    const docker = join(dir, 'docker');
    writeFileSync(docker, `#!/bin/sh\nprintf '%s\n' "$*" >> "$FIXTURE_LOG"\ncase "$*" in *' build '*) exit 47 ;; esac\n`);
    chmodSync(docker, 0o755);
    const result = spawnSync('sh', [resolve(import.meta.dirname, 'recovery-test.sh')], {
      env: {...process.env, PATH:dir + ':' + process.env.PATH, FIXTURE_LOG:log,
        COMPOSE_PROJECT_NAME:'production', DATABASE_URL:'production'}, encoding:'utf8'
    });
    assert.equal(result.status, 47, result.stderr);
    const calls = readFileSync(log, 'utf8').trim().split('\n');
    assert(calls.every(line => line.startsWith('compose --env-file /dev/null -p gather-recovery-')));
    assert.equal(new Set(calls.map(line => line.match(/ -p ([^ ]+)/)[1])).size, 1);
    assert(!calls.some(line => line.includes('production')));
    assert.match(calls.at(-1), /down -v --remove-orphans$/);
  } finally {rmSync(dir, {recursive:true, force:true});}
});
