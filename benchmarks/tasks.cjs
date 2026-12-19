// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Each step is [literal shell command, required substring in its tool result].
const fs = require('node:fs');
const { execFileSync } = require('node:child_process');
const assert = require('node:assert/strict');
const range = n => Array.from({ length: n }, (_, i) => i);
const lines = (n, fn) => range(n).map(fn).join('\n') + '\n';
const write = (dir, name, text) => fs.writeFileSync(dir + '/' + name, text);
const read = (dir, name) => fs.readFileSync(dir + '/' + name, 'utf8');
const fixture = files => dir => {
  for (const [name, text] of Object.entries(files)) write(dir, name, text);
};
const dense = seed => lines(260, i => `${i}: ${Math.imul(i + seed, 0x76543211) >>> 0}`);
const logs = n => 'polling backend\n'.repeat(n) + 'failure code=E417\n' + 'waiting to retry\n'.repeat(n);
function repo(dir, env) {
  // Only the disposable fixture directory is initialized; never the checkout.
  const git = (...args) => execFileSync('git', args, { cwd: dir, env });
  git('init', '-q');
  for (const i of range(90)) write(dir, `service${i}.ini`, `service=${i}\nport=80\n`);
  git('add', '.');
  for (const i of range(90)) write(dir, `service${i}.ini`, `service=${i}\nport=${i === 45 ? 9999 : 443}\n`);
}
function services(dir) {
  for (const i of range(120)) write(dir, `svc${i}.py`, lines(45, j => `def fn${j}(x): return x + ${j + i}`) + `def limit(): return ${i === 73 ? 9 : 10}\n`);
  write(dir, 'check.py', `import importlib
for i in range(120):
    mod = importlib.import_module(f'svc{i}')
    assert mod.limit() == 10, i
    for j in range(45):
        assert getattr(mod, f'fn{j}')(1) == 1+i+j
print('120 services OK')
`);
}
const check = ['python3 -B check.py', '120 services OK'];
const fix = ["sed -i 's/limit(): return 9$/limit(): return 10/' svc73.py && tail -1 svc73.py", 'return 10'];
function verifyServices(dir) {
  for (const i of range(120)) assert.match(read(dir, `svc${i}.py`), /def limit\(\): return 10\n$/);
}
const jobs = [];
function task(id, prompt, setup, steps, verify) {
  jobs.push({ id, prompt, setup, steps, verify });
}

task('lookup', 'Find the configured port.', fixture({ 'config.ini': 'port=8765\n' }), [['cat config.ini', '8765']
]);

task('search', 'Find the one nonstandard service limit and inspect the caller.', services, [
  ["grep -n 'limit(): return 9$' svc*.py", 'svc73.py'],
  ['cat check.py', 'mod.limit()']
]);

task('failure', 'Diagnose the failing assertion without modifying files.', services, [
  ['python3 -B check.py', 'AssertionError: 73'],
  ['tail -4 svc73.py', 'return 9']
]);

task('repair', 'Fix the service limit regression and rerun checks.', services, [
  ['cat check.py', 'mod.limit()'],
  ['python3 -B check.py', 'AssertionError: 73'],
  ['tail -5 svc73.py', 'return 9'],
  fix,
  check
], verifyServices);

task('status', 'List untracked files and check their count.', (dir, env) => {
  services(dir);
  execFileSync('git', ['init', '-q'], { cwd: dir, env });
}, [
  ['git status --short', 'svc73.py'],
  ['git ls-files --others | wc -l', '121']
]);

task('diff', 'Find the anomalous port change among 90 services.', repo, [
  ['git diff', '9999'],
  ['git diff -- service45.ini', '9999']
]);

task('logs', 'Find the failure code and count retries.', fixture({ 'app.log': logs(450) }), [
  ['cat app.log', 'E417'],
  ['grep failure app.log', 'E417'],
  ['grep -c retry app.log', '450']
]);

task('dense', 'Inspect the full event list and report row 131.', fixture({ events: dense(1) }), [
  ['cat events', '259:'],
  ["sed -n '132p' events", '131:']
]);

task('reread', 'Check the event list twice and count the rows.', fixture({ events: dense(1) }), [
  ['cat events', '259:'],
  ['cat events', /259:|byte-for-byte identical/],
  ['wc -l events', '260']
]);

task('changed', 'Append an event and check the new tail without losing old rows.', fixture({ events: dense(1) }), [
  ['cat events', '259:'],
  ["echo '260: done' >>events && wc -l events", '261'],
  ['cat events', '260: done']], dir => assert.equal(read(dir, 'events'), dense(1) + '260: done\n'));

task('large-review', 'Review the port migration, correct the outlier and validate all 90 services.', repo, [
  ['git diff --stat', '90 files changed'],
  ['git diff', '9999'],
  ['git diff -- service45.ini', '9999'],
  ...[0, 20, 40, 60, 80].map(i => [`cat service${i}.ini`, 'port=443']),
  ["sed -i 's/9999/443/' service45.ini && cat service45.ini", 'port=443'],
  ["grep -h '^port=' *.ini | sort | uniq -c", '90 port=443'],
  ['git diff --check && echo clean', 'clean'],
  ['git diff --stat', /90 files changed|byte-for-byte identical/]],
dir => {
  for (const i of range(90)) assert.equal(read(dir, `service${i}.ini`), `service=${i}\nport=443\n`);
});

task('large-incident', 'Inspect all 12 worker logs, collect failure codes and verify a summary.', dir => {
  for (const i of range(12)) write(dir, `worker${i}.log`, logs(350).replace('E417', 'E' + (400 + i)));
}, [...range(12).map(i => [`cat worker${i}.log`, 'E' + (400 + i)]),
  ["grep -h 'failure' worker*.log | sort > report && wc -l report", '12'],
  ['cat report', 'E411'],
  ['sort -u report | wc -l', '12']],
dir => assert.equal(read(dir, 'report'), lines(12, i => `failure code=E${400 + i}`)));

task('large-repair', 'Inspect neighboring modules, repair the failing service and add a regression test.', services, [
  ['cat check.py', 'mod.limit()'],
  ['python3 -B check.py', 'AssertionError: 73'],
  ...range(10).map(i => [`cat svc${i + 68}.py`, 'def limit']),
  fix,
  check,
  ["printf 'import svc73\\nassert svc73.limit() == 10\\n' > regression.py && cat regression.py", 'assert svc73'],
  ['python3 -B regression.py && echo PASS', 'PASS'],
  ['cat svc73.py', 'return 10'],
  ['python3 -B check.py', '120 services OK']],
dir => {
  verifyServices(dir); assert.equal(read(dir, 'regression.py'), 'import svc73\nassert svc73.limit() == 10\n');
});

task('large-dense', 'Inspect all 16 shards, count records and validate the merged export.', dir => {
  for (const i of range(16)) write(dir, `part${i}.txt`, dense(1000 * i));
}, [...range(16).map(i => [`cat part${i}.txt`, '259:']),
  ['wc -l part*.txt', '4160 total'],
  ['cat part*.txt > merged && wc -l merged', '4160'],
  ['head -2 merged', '0:'],
  ['tail -2 merged', '259:']],
dir => assert.equal(read(dir, 'merged'), range(16).map(i => `part${i}.txt`).sort().map(f => read(dir, f)).join('')));
const modules = range(8).map(i => `client${i}.py`);
const source = i => `import json\ndef load(row):\n    return json.loads(row)['user_id'] + ${i}\n`;
const migrated = i => source(i).replace("['user_id']", "['account_id']");

task('large-migration', 'Migrate eight clients from user_id to account_id. Verify each client and the complete suite.', dir => {
  modules.forEach((name, i) => write(dir, name, source(i)));
  write(dir, 'suite.py', `import importlib, json, sys
for i in map(int,sys.argv[1:] or range(8)):
    fn=importlib.import_module(f'client{i}').load
    for j in range(500):
        assert fn(json.dumps({'account_id':j})) == j+i
print('PASS')
`);
}, [
  ['cat suite.py', 'account_id'],
  ['python3 -B suite.py', 'KeyError'],
  ['grep -n user_id client*.py', 'client7.py'],
  ...modules.flatMap((name, i) => [
    [`sed -i 's/user_id/account_id/g' ${name} && cat ${name}`, 'account_id'],
    [`python3 -B suite.py ${i}`, 'PASS'],
  ]),
  ['python3 -B suite.py', 'PASS'],
  ['grep -l account_id client*.py | wc -l', '8']
], dir => modules.forEach((name, i) => assert.equal(read(dir, name), migrated(i))));


task('large-debug', 'Find why an import drops zero values, fix it, regenerate the export and check all batches.', dir => {
  for (const i of range(6)) write(dir, `batch${i}.json`, JSON.stringify(range(250).map(n => n + i)));
  write(dir, 'convert.py', `import json,sys
i=sys.argv[1]
data=json.load(open(f'batch{i}.json'))
rows=[v for v in data if v]
with open(f'out{i}.json','w') as f: json.dump(rows,f)
print(f'converted {len(rows)} rows')
`);
  write(dir, 'verify.py', `import json
for i in range(6):
    assert json.load(open(f'batch{i}.json'))==json.load(open(f'out{i}.json')),i
print('all values preserved')
`);
}, [
  ['cat convert.py', 'if v'],
  ['cat verify.py', 'assert'],
  ...range(6).map(i => [`python3 convert.py ${i}`, `converted ${i ? 250 : 249}`]),
  ['python3 verify.py', 'AssertionError: 0'],
  ['cat batch0.json', '[0,1'],
  ['cat out0.json', '[1, 2'],
  ["sed -i 's/if v]/if v is not None]/' convert.py && cat convert.py", 'is not None'],
  ...range(6).map(i => [`python3 convert.py ${i}`, 'converted 250']),
  ['cat out0.json', '[0, 1'],
  ['python3 verify.py', 'all values preserved']
], dir => {
  for (const i of range(6)) assert.deepEqual(JSON.parse(read(dir, `out${i}.json`)), range(250).map(n => n + i));
});
module.exports = jobs;
