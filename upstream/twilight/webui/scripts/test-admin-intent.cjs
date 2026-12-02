const assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),{test}=require('node:test'),ts=require('typescript');
function client(){
 const wire=[],cache={};
 function load(name){
  if(cache[name])return cache[name];const output={};cache[name]=output;
  const file=path.join(__dirname,'../src/lib',name+'.ts');
  const compiled=ts.transpileModule(fs.readFileSync(file,'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText;
  vm.runInNewContext(compiled,{exports:output,process:{env:{}},Headers,Response,URL,URLSearchParams,AbortController,AbortSignal,DOMException,TextDecoder,setTimeout,clearTimeout,console,
   fetch:async(url,init)=>{wire.push({url,init});return Response.json({success:true,message:'fixture only',data:{}})},
   require:n=>n==='./deep-clone'?{deepClone:structuredClone}:n==='./session-events'?{emitSessionExpired(){},shouldTreatAsSessionExpired(){return false}}:load(n.slice(2))
  });return output;
 }
 return {api:load('api').api,request:load('api-request').apiRequest,wire};
}
test('promotion button reaches fetch with the required explicit intent',async()=>{
 const {api,wire}=client();await api.promotionExample();assert.equal(wire.length,1);assert.equal(wire[0].url,'/api/v2/admin/telegram/promotion/example');assert.equal(wire[0].init.method,'POST');assert.equal(new Headers(wire[0].init.headers).get('X-Twilight-Intent'),'promotion-example');assert.equal(new Headers(wire[0].init.headers).get('X-Twilight-Client'),'webui');
});
test('record deletion preserves password revision and operation intent',async()=>{
 const {api,wire}=client();await api.deleteAdminRecord('drafts','fixture-id','fixture-revision','fixture-only');const {url,init}=wire[0];assert.equal(url,'/api/v2/admin/records/drafts/fixture-id');assert.equal(init.method,'DELETE');assert.equal(new Headers(init.headers).get('X-Twilight-Intent'),'record-delete');assert.equal(JSON.parse(init.body).revision,'fixture-revision');assert.equal(JSON.parse(init.body).password,'fixture-only');
});
test('ordinary settings reads never invent a privileged intent',async()=>{
 const {api,wire}=client();await api.adminSettingsIndex();assert.equal(new Headers(wire[0].init.headers).get('X-Twilight-Intent'),null);
});
test('explicit caller headers retain precedence',async()=>{
 const {request,wire}=client();await request('/fixture',{method:'POST',headers:{'X-Twilight-Intent':'existing'},body:'{}'},{intent:'fallback'});assert.equal(new Headers(wire[0].init.headers).get('X-Twilight-Intent'),'existing');
});
