const {test}=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const path=require('node:path');
const source=fs.readFileSync(path.join(__dirname,'../assets/js/main.js'),'utf8');
const names=['nickname','province','sector','farm_and_goal','contact'];

function fixture(id,response){
  const values=['Synthetic tester','กรุงเทพมหานคร','เลี้ยงปลา','Synthetic test only','TEST-NOT-A-REAL-CONTACT'];
  const fields=Object.fromEntries(names.map((n,i)=>[n,{value:values[i],disabled:false,focus(){}}]));
  fields._gotcha={value:'',disabled:false};
  const consent={checked:false,disabled:false,reportValidity(){return this.checked}};
  fields.consent=consent;
  const submit={disabled:true,textContent:''},reset={disabled:false};
  const controls=[...Object.values(fields),submit,reset];
  const out={textContent:'',dataset:{},scrollIntoView(){}};
  const mode={},panel={hidden:true},events={},calls=[];
  const f={
    elements:{namedItem:n=>fields[n]},
    reportValidity:()=>true,
    querySelectorAll:()=>controls,
    setAttribute(){},removeAttribute(){},
    addEventListener:(event,handler)=>events[event]=handler,
    reset(){for(const n of names)fields[n].value='';consent.checked=false;events.reset?.()}
  };
  const map={'#menu':{},nav:{},'#partner-form':f,output:out,'#apply-submit':submit,
    '#consent':consent,'#form-mode':mode,'#consent-panel':panel};
  const context={
    document:{querySelector:s=>map[s],querySelectorAll:()=>[]},
    window:{SMART_FARM_FORM_ID:id},
    FormData,AbortController,setTimeout,clearTimeout,
    IntersectionObserver:class{observe(){}},
    fetch:async(url,opts)=>{
      calls.push([url,opts]);
      return response();
    }
  };
  vm.runInNewContext(source,context);
  return {fields,consent,submit,reset,out,mode,panel,calls,f,
    send:()=>f.onsubmit({preventDefault(){}})};
}
const success=()=>({ok:true,json:async()=>({ok:true,next:'/thanks'})});
test('unconfigured / invalid IDs remain review-only with no request',async()=>{
  for(const id of ['',undefined,'https://wrong.example']){
    const x=fixture(id,success);await x.send();
    assert.equal(x.panel.hidden,true);assert.equal(x.calls.length,0);
    assert.equal(x.out.dataset.state,'preview');
  }
});
test('consent and whitespace validation block sending',async()=>{
  const x=fixture('mock123',success);await x.send();assert.equal(x.calls.length,0);
  assert.equal(x.consent.required,true);x.consent.checked=true;x.fields.nickname.value='   ';
  await x.send();assert.equal(x.calls.length,0);assert.equal(x.out.dataset.state,'error');
});
test('honeypot blocks request',async()=>{
  const x=fixture('mock123',success);x.consent.checked=true;x.fields._gotcha.value='bot';
  await x.send();assert.equal(x.calls.length,0);assert.equal(x.out.dataset.state,'error');
});
test('accepted response posts only permitted fields and resets',async()=>{
  const x=fixture('mock123',success);x.consent.checked=true;await x.send();
  assert.equal(x.calls.length,1);const [url,opts]=x.calls[0];
  assert.equal(url,'https://formspree.io/f/mock123');
  assert.equal(opts.method,'POST');
  assert.equal(opts.headers.Accept,'application/json');
  assert.deepEqual([...opts.body.keys()],[...names,'consent','_gotcha']);
  assert.equal(opts.body.get('consent'),'yes');
  assert.equal(x.out.dataset.state,'success');
  assert.equal(x.fields.contact.value,'');
  assert.equal(x.consent.checked,false);
  assert.equal(x.submit.disabled,false);
});
test('simultaneous submit blocked while pending',async()=>{
  let resolve;const pending=new Promise(r=>resolve=r);
  const x=fixture('mock123',()=>pending);x.consent.checked=true;
  const first=x.send();assert.equal(x.submit.disabled,true);
  await x.send();assert.equal(x.calls.length,1);
  resolve(success());await first;
  assert.equal(x.out.dataset.state,'success');
});
test('rejection, malformed response and network failure retain values and never show success',async()=>{
  for(const response of [
    ()=>({ok:false,status:429}),
    ()=>({ok:false,status:400}),
    ()=>({ok:false,status:500}),
    ()=>({ok:true,json:async()=>({error:'unexpected'})}),
    ()=>({ok:true,json:async()=>({})}),
    ()=>({ok:true,json:async()=>{throw Error('not json')}}),
    ()=>{throw Error('network failed')}
  ]){
    const x=fixture('mock123',response);x.consent.checked=true;await x.send();
    assert.equal(x.out.dataset.state,'error');
    assert.equal(x.fields.contact.value,'TEST-NOT-A-REAL-CONTACT');
    assert.equal(x.consent.checked,true);
    assert.equal(x.submit.disabled,false);
  }
});
