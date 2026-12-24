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

// Local Responses replay. No real model, credentials or user configuration.
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const os = require('node:os');
const {spawn} = require('node:child_process');
const enc = require('js-tiktoken').getEncoding('o200k_base');
const model = 'gpt-5.4';
const bin = {
  Toki: path.resolve('tk'),
  Pi: process.env.PI_BIN || 'pi',
  Codex: 'codex'
};
const encode = x => enc.encode(JSON.stringify(x), [], []);
const jobs = require('./tasks.cjs');

function launch(agent, home, base, prompt, env) {
  const write = (file, data) => fs.writeFileSync(path.join(home, file), data);
  switch (agent) {
    case 'Toki':
      write('config.yaml', `providers:\n  fixture:\n    api: openai-responses\n    base_url: ${base}\n    auth: none\n    models:\n      ${model}: {}\n`);
      return ['--config', home + '/config.yaml', '--model', 'fixture/' + model, '-p', prompt];
    case 'Pi':
      env.PI_CODING_AGENT_DIR = home;
      write('models.json', JSON.stringify({
        providers: {
          fixture: {
            api: 'openai-responses',
            baseUrl: base,
            apiKey: 'mock-only',
            models: [{
              id: model,
              contextWindow: 256000,
              maxTokens: 8192
            }]
          }
        }
      }));
      return ['--offline', '--no-session', '--no-approve', '--model', 'fixture/' + model, '-p', prompt];
    case 'Codex':
      env.CODEX_HOME = home;
      write('config.toml', `model = "${model}"\nmodel_provider = "fixture"\ncheck_for_update_on_startup = false\n[analytics]\nenabled = false\n[model_providers.fixture]\nname = "Fixture"\nbase_url = "${base}"\nwire_api = "responses"\nrequest_max_retries = 0\nstream_max_retries = 0\n`);
      return ['exec', '--ephemeral', '--skip-git-repo-check', '--sandbox', 'workspace-write', prompt];
  }
}

function respond(res, n, item) {
  res.writeHead(200, {
    'Content-Type': 'text/event-stream',
    'Cache-Control': 'no-cache'
  });
  let seq = 0;
  function emit(type, payload) {
    res.write(`event: ${type}\ndata: ${JSON.stringify({
      type,
      sequence_number: seq++,
      ...payload
    })}\n\n`);
  }
  const response = {
    id: `resp_${n}`,
    object: 'response',
    model,
    created_at: 1700000000,
    status: 'in_progress',
    output: []
  };
  emit('response.created', {
    response
  });
  const start = {
    ...item,
    status: 'in_progress'
  };
  if (item.type === 'function_call') start.arguments = '';else start.content = [];
  emit('response.output_item.added', {
    output_index: 0,
    item: start
  });
  const id = {
    item_id: item.id,
    output_index: 0
  };
  if (item.type === 'function_call') {
    emit('response.function_call_arguments.delta', {
      ...id,
      delta: item.arguments
    });
    emit('response.function_call_arguments.done', {
      ...id,
      arguments: item.arguments
    });
  } else {
    const part = item.content[0];
    emit('response.content_part.added', {
      ...id,
      content_index: 0,
      part: {
        ...part,
        text: ''
      }
    });
    emit('response.output_text.delta', {
      ...id,
      content_index: 0,
      delta: part.text
    });
    emit('response.output_text.done', {
      ...id,
      content_index: 0,
      text: part.text
    });
    emit('response.content_part.done', {
      ...id,
      content_index: 0,
      part
    });
  }
  emit('response.output_item.done', {
    output_index: 0,
    item
  });
  emit('response.completed', {
    response: {
      ...response,
      status: 'completed',
      output: [item]
    }
  });
  res.end();
}

async function run(agent, job, mode) {
  const skillTool = mode === 'skill';
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'tk-bench-'));
  const home = path.join(root, 'home'),
    cwd = path.join(root, 'work');
  fs.mkdirSync(home);
  fs.mkdirSync(cwd);
  const env = {
    HOME: home,
    PATH: process.env.PATH,
    LANG: 'C.UTF-8',
    PI_OFFLINE: '1',
    NO_PROXY: '127.0.0.1',
    HTTPS_PROXY: 'http://127.0.0.1:1',
    HTTP_PROXY: 'http://127.0.0.1:1'
  };
  let n = 0, input = 0, output = 0, first = 0, reuse = 0;
  let previous = [], truncated = 0, missing = 0, problem;
  const server = http.createServer(async (req, res) => {
    try {
      if (req.method !== 'POST' || req.url !== '/v1/responses') {
        res.writeHead(404).end();
        return;
      }
      const chunks = [];
      for await (const chunk of req) chunks.push(chunk);
      const body = JSON.parse(Buffer.concat(chunks));
      if (body.model !== model || !JSON.stringify(body.input).includes(job.prompt)) throw Error('unexpected model or prompt');
      const names = body.tools.map(t => t.name);
      const name = names.find(v => ['bash', 'exec_command', 'shell_command'].includes(v));
      if (mode) job.checkPrompt(mode, body);
      if (!name) throw Error('no shell: ' + names);
      if (n > job.steps.length) throw Error('unexpected extra request');
      if (n) {
        const result = body.input.find(i => i.type === 'function_call_output' && i.call_id === 'call_' + n);
        const expected = job.steps[n - 1][1],
          actual = JSON.stringify(result?.output) || '';
        if (Array.isArray(job.steps[n - 1][0])) job.checkLoad(mode, job.steps[n - 1][0], result?.output);
        const cut = actual.includes('Warning: truncated output');
        if (cut) truncated++;
        if (!result || !(typeof expected === 'string' ? actual.includes(expected) : expected.test(actual))) {
          // Only broad reads have a later targeted check for an omitted detail.
          const broad = /^(git diff|cat (app|worker[0-9]+)\.log)$/.test(job.steps[n-1][0]);
          if (!broad || !cut || !actual.includes('Process exited with code 0')) {
            throw Error(`step ${n} missing expected output`);
          }
          missing++;
        }
      }
      // Hypothetical warm-cache counter, not a provider usage report.
      if (mode) job.normalize(body.input, root);
      const ids = encode({
        instructions: body.instructions,
        tools: body.tools,
        input: body.input
      });
      let shared = 0;
      while (shared < previous.length && ids[shared] === previous[shared]) shared++;
      if (shared >= 1024) reuse += Math.floor(shared / 128) * 128;
      previous = ids;
      const cost = ids.length;
      input += cost;
      if (!n) first = cost;
      const command = job.steps[n++]?.[0];
      const load = Array.isArray(command);
      const item = command ? {
        type: 'function_call',
        name: load && skillTool ? 'skill' : name,
        id: 'fc_' + n,
        call_id: 'call_' + n,
        status: 'completed',
        arguments: JSON.stringify(load && skillTool ? {names: command} : name === 'exec_command' ? {
          cmd: command,
          login: false
        } : {
          command: load ? job.readCommand(mode, command) : command
        })
      } : {
        type: 'message',
        id: 'msg_' + n,
        role: 'assistant',
        status: 'completed',
        content: [{
          type: 'output_text',
          text: 'DONE',
          annotations: []
        }]
      };
      output += encode(item).length;
      respond(res, n, item);
    } catch (e) {
      problem = e;
      res.writeHead(400).end();
    }
  });
  try {
    job.setup(cwd, env);
    await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
    const args = launch(agent, home, `http://127.0.0.1:${server.address().port}/v1`, job.prompt, env);
    if (mode) fs.appendFileSync(path.join(home, 'config.yaml'), `skills:\n  ${job.skillConfig}\n`);
    const child = spawn(bin[agent], args, {
      cwd,
      env,
      timeout: 90000,
      stdio: ['ignore', 'pipe', 'pipe']
    });
    let stdout = '',
      stderr = '';
    child.stdout.on('data', d => stdout += d);
    child.stderr.on('data', d => stderr += d);
    const code = await new Promise((ok, fail) => {
      child.on('error', fail);
      child.on('close', ok);
    });
    if (problem) throw problem;
    if (code !== 0 || !stdout.includes('DONE') || n !== job.steps.length + 1) throw Error(`exit ${code}, ${n} requests: ${stderr.slice(-480)}`);
    job.verify?.(cwd);
    console.log([job.id, mode ?? agent, n, first, input, output, input + output, reuse, input + output - reuse, truncated, missing].join(','));
  } finally {
    server.close();
    server.closeAllConnections();
    fs.rmSync(root, {
      recursive: true,
      force: true
    });
  }
}
module.exports = run;
if (require.main === module) (async () => {
  for (const id of process.argv.slice(2)) {
    if (!jobs.some(job => job.id === id)) throw Error('Unknown task: ' + id);
  }
  console.log('task,agent,requests,first_input,input,output,total,simulated_read,simulated_without_read,truncated,missing_markers');
  for (const job of jobs) {
    if (process.argv.length > 2 && !process.argv.slice(2).includes(job.id)) continue;
    for (const agent of Object.keys(bin)) {
      try { await run(agent, job); }
      catch (err) { throw Error(`${job.id}/${agent}: ${err.message}`); }
    }
  }
})().catch(err => {
  console.error(err.message);
  process.exitCode = 1;
});
