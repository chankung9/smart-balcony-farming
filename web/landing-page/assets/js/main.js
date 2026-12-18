const q=s=>document.querySelector(s),menuBtn=q('#menu'),navEl=q('nav');
menuBtn.onclick=()=>menuBtn.setAttribute('aria-expanded',navEl.classList.toggle('open'));navEl.onclick=()=>{navEl.classList.remove('open');menuBtn.setAttribute('aria-expanded',false)};

const f=q('#partner-form'),out=q('output'),submit=q('#apply-submit'),consent=q('#consent');
const formId=window.SMART_FARM_FORM_ID;
const live=typeof formId==='string' && /^[A-Za-z0-9]{1,64}$/.test(formId);
const endpoint=live?'https://formspree.io/f/'+formId:null;
const fields=['nickname','province','sector','farm_and_goal','contact'];
let sending=false;
if(live){
  q('#form-mode').textContent='ส่งใบสมัครเพื่อติดต่อพูดคุยกับผู้ดูแลโครงการ';
  q('#consent-panel').hidden=false;
  consent.required=true;
  submit.textContent='ส่งใบสมัคร →';
}else{
  q('#form-mode').textContent='โหมดทดลอง: ข้อมูลจะไม่ถูกส่งหรือบันทึก';
}
submit.disabled=false;

function report(message,state){
  out.textContent=message;
  out.dataset.state=state;
  out.scrollIntoView({block:'nearest'});
}
f.addEventListener('input',()=>{if(!sending)out.textContent=''});
f.addEventListener('reset',()=>{if(!sending)out.textContent=''});
f.onsubmit=async e=>{
  e.preventDefault();
  if(sending||!f.reportValidity())return;
  const data=new FormData();
  for(const name of fields){
    const field=f.elements.namedItem(name);
    const value=field.value.trim();
    if(!value){
      report('กรุณากรอกข้อมูลให้ครบถ้วน','error');
      field.focus();
      return;
    }
    data.set(name,value);
  }
  if(!live){
    report('สรุปใบสมัคร • ยังไม่ได้ส่ง\n'+fields.map(name=>data.get(name)).join('\n'),'preview');
    return;
  }
  if(!consent.checked){
    consent.reportValidity();
    return;
  }
  if(f.elements.namedItem('_gotcha').value){
    report('ไม่สามารถส่งใบสมัครได้ กรุณาโหลดหน้าใหม่','error');
    return;
  }
  data.set('consent','yes');
  data.set('_gotcha','');
  sending=true;
  const controls=Array.from(f.querySelectorAll('input,textarea,select,button'));
  const prior=controls.map(el=>el.disabled);
  controls.forEach(el=>el.disabled=true);
  f.setAttribute('aria-busy','true');
  submit.textContent='กำลังส่ง…';
  report('กำลังส่งใบสมัคร','pending');
  const controller=new AbortController();
  const timeout=setTimeout(()=>controller.abort(),20000);
  try{
    const response=await fetch(endpoint,{
      method:'POST',headers:{Accept:'application/json'},body:data,
      credentials:'omit',redirect:'error',signal:controller.signal,
      referrerPolicy:'strict-origin-when-cross-origin'
    });
    if(!response.ok){
      if(response.status===429){
        report('มีการส่งใบสมัครจำนวนมาก กรุณาลองใหม่ภายหลัง ข้อมูลที่กรอกยังอยู่','error');
      }else{
        report('ส่งใบสมัครไม่สำเร็จ กรุณาลองใหม่ภายหลัง ข้อมูลที่กรอกยังอยู่','error');
      }
      return;
    }
    const result=await response.json();
    if(!result||result.error||result.errors||(result.ok!==true&&typeof result.next!=='string')){
      report('ยังยืนยันผลการส่งไม่ได้ ข้อมูลที่กรอกยังอยู่ กรุณาหลีกเลี่ยงการส่งซ้ำทันที','error');
      return;
    }
    f.reset();
    report('ส่งใบสมัครแล้ว ขอบคุณที่สนใจเข้าร่วมโครงการ','success');
  }catch{
    report('ยังยืนยันผลการส่งไม่ได้ อาจเกิดจากการเชื่อมต่อขัดข้อง ข้อมูลที่กรอกยังอยู่ กรุณาหลีกเลี่ยงการส่งซ้ำทันที','error');
  }finally{
    clearTimeout(timeout);
    controls.forEach((el,i)=>el.disabled=prior[i]);
    f.removeAttribute('aria-busy');
    submit.textContent='ส่งใบสมัคร →';
    sending=false;
  }
};

const io=new IntersectionObserver(entries=>entries.forEach(e=>{if(e.isIntersecting){e.target.classList.add('show');io.unobserve(e.target)}}));document.querySelectorAll('section').forEach(s=>io.observe(s));
