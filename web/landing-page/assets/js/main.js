const q=s=>document.querySelector(s),menuBtn=q('#menu'),navEl=q('nav');
menuBtn.onclick=()=>menuBtn.setAttribute('aria-expanded',navEl.classList.toggle('open'));navEl.onclick=()=>{navEl.classList.remove('open');menuBtn.setAttribute('aria-expanded',false)};
const f=q('form'),out=q('output');f.onsubmit=e=>{e.preventDefault();out.textContent='\nสรุปใบสมัคร • ยังไม่ได้ส่ง\n'+Array.from(f.querySelectorAll('input,select,textarea'),x=>x.value.trim()).join('\n');out.scrollIntoView({block:'nearest'})};f.onreset=f.oninput=()=>out.textContent='';
const io=new IntersectionObserver(entries=>entries.forEach(e=>{if(e.isIntersecting){e.target.classList.add('show');io.unobserve(e.target)}}));document.querySelectorAll('section').forEach(s=>io.observe(s))
