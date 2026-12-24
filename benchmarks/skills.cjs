// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const run = require('./compare.cjs');
const jobs = require('./tasks.cjs');
const lookup = jobs.find(job => job.id === 'lookup');
const one = [['review'], 'Review the settings.'];
const many = [['review', 'ports'], /Review the settings\.[\s\S]*Check the port\./];
const cases = [
  ...jobs,
  ...Object.entries({one: [one], multiple: [many], repeated: [one, one, one]})
    .map(([id, loads]) => ({...lookup, id, steps: [...loads, ...lookup.steps]}))
];

const descriptions = {review: 'Review the settings.', ports: 'Check the port.'};
function source(name) {
  return `---\nname: ${name}\ndescription: ${descriptions[name]}\n---\n${descriptions[name]}\n`;
}

// Stabilize only generated paths in the measured copy of each request.
function normalize(input, root) {
  const logs = new Map();
  for (const item of input) {
    if (item.type !== 'function_call_output') continue;
    item.output = item.output.replaceAll(root, '/tmp/tk-bench-XXXXXX')
      .replace(/\$TOKI_OUTPUT\/\d+\.log/g, file => {
        if (!logs.has(file)) logs.set(file, `$TOKI_OUTPUT/${String(logs.size).padStart(10, '0')}.log`);
        return logs.get(file);
      });
  }
}

function checkPrompt(mode, body) {
  const tools = body.tools.map(t => t.name);
  assert.equal(tools.includes('skill'), mode === 'skill');
  const prompt = {bash: 'run cat', command: 'skill NAME [NAME...]', skill: 'Use the skill tool'};
  assert.ok(JSON.stringify(body.input).includes(prompt[mode]), `wrong prompt for ${mode}`);
}

function readCommand(mode, names) {
  if (mode === 'command') return 'skill ' + names.join(' ');
  return 'cat ' + names.map(n => `"$TOKI_SKILLS/${n}/SKILL.md"`).join(' ');
}

function checkLoad(mode, names, output) {
  // Compare the entire payload, including framing, order and trailing newlines.
  const prefix = mode === 'skill' ? '' : 'exit 0\n';
  const labels = mode !== 'bash' && names.length > 1;
  assert.equal(output, prefix + names.map(n => (labels ? `\n${n}:\n` : '') + source(n)).join(''));
}

function setup(job, cwd, env) {
  job.setup(cwd, env);
  for (const name of Object.keys(descriptions)) {
    const dir = path.join(env.HOME, '.skills', name);
    fs.mkdirSync(dir, {recursive: true});
    fs.writeFileSync(path.join(dir, 'SKILL.md'), source(name));
  }
}

(async () => {
  console.log('task,mode,requests,first_input,input,output,total,simulated_read,simulated_without_read,truncated,missing_markers');
  for (const job of cases) {
    for (const mode of ['bash', 'skill', 'command']) {
      const skillConfig = {bash: 'command: false', command: 'command: true', skill: 'tool: true'}[mode];
      await run('Toki', {...job, skillConfig, normalize, checkPrompt, checkLoad, readCommand, setup: setup.bind(null, job)}, mode);
    }
  }
})().catch(err => {
  console.error(err.message);
  process.exitCode = 1;
});
