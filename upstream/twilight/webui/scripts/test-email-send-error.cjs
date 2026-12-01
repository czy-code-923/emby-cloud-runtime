const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const ts = require('typescript');

function client(envelope) {
  const output = {};
  let calls = 0;
  const compiled = ts.transpileModule(fs.readFileSync(path.join(__dirname, '../src/lib/api-request.ts'), 'utf8'), {
    compilerOptions: {module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020},
  }).outputText;
  vm.runInNewContext(compiled, {
    exports: output, process: {env: {}}, Headers, Response, URL, AbortController, AbortSignal, DOMException, TextDecoder,
    setTimeout, clearTimeout, console,
    fetch: async () => { calls++; return Response.json(envelope, {status: 502}); },
    require: name => name === './deep-clone' ? {deepClone: structuredClone} : {emitSessionExpired() {}, shouldTreatAsSessionExpired() { return false; }},
  });
  return {request: () => output.apiRequest('/settings/email/send-code', {method:'POST', body:JSON.stringify({purpose:'bind', email:'fixture@example.test'})}), calls: () => calls};
}

test('SMTP rejection preserves the safe mail error and does not retry the POST', async () => {
  const message = '邮件发送失败，请稍后重试，如持续失败请联系管理员';
  const api = client({success:false, error_code:'EMAIL_SEND_FAILED', message});
  await assert.rejects(api.request(), error => {
    assert.equal(error.message, message);
    assert.equal(error.errorCode, 'EMAIL_SEND_FAILED');
    assert.equal(error.status, 502);
    return true;
  });
  assert.equal(api.calls(), 1);
});

test('a real gateway failure still shows the service diagnostic', async () => {
  for (const envelope of [{success:false, message:'Bad Gateway'}, {success:false, error_code:'EMAIL_SEND_FAILED'}]) {
    await assert.rejects(client(envelope).request(), error => /后端服务暂不可用/.test(error.message));
  }
});
