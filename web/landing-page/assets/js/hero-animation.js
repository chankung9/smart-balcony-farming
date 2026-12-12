(()=>{
const hero=document.querySelector('.pic'),paths=[...hero.querySelectorAll('.route')],dots=hero.querySelectorAll('.packet'),pulse=hero.querySelector('#pulse'),icon=hero.querySelector('#playIcon');
const lengths=paths.map(p=>p.getTotalLength()),motion=matchMedia('(prefers-reduced-motion: reduce)');
let paused=motion.matches,hover=false,frame=0,elapsed=0,last;
function draw(){
 const t=elapsed%6400;
 paths.forEach((p,i)=>{
 const start=[0,380,760,3330][i],u=(t-start)/(i===3?2500:2470);
 const visible=u>=0&&u<=1;
 dots[i].setAttribute('opacity',visible?Math.min(1,u*9,(1-u)*9):0);
 if(visible){const point=p.getPointAtLength(lengths[i]*u);dots[i].setAttribute('transform','translate('+point.x+' '+point.y+')')}
 });
 const v=Math.max(0,Math.min(1,(t-3050)/900));
 pulse.setAttribute('r',52+35*v);pulse.setAttribute('opacity',Math.sin(Math.PI*v)*.9);
}
function tick(now){if(last!==undefined)elapsed+=Math.min(70,now-last);last=now;draw();frame=requestAnimationFrame(tick)}
function sync(){
 cancelAnimationFrame(frame);last=undefined;
 const stopped=paused||hover;
 icon.textContent=stopped?'▶':'Ⅱ';
 hero.setAttribute('aria-pressed',String(paused));
 hero.title=paused?'กดเพื่อเล่นต่อ':hover?'เลื่อนเมาส์ออกเพื่อเล่นต่อ หรือคลิกเพื่อหยุดค้าง':'แตะเพื่อหยุดชั่วคราว';
 if(!stopped&&!document.hidden)frame=requestAnimationFrame(tick)
}
hero.onpointerenter=e=>{if(e.pointerType==='mouse'){hover=true;sync()}};
hero.onpointerleave=e=>{if(e.pointerType==='mouse'){hover=false;sync()}};
hero.onclick=()=>{paused=!paused;if(!paused)hover=false;sync()};
hero.onkeydown=e=>{if(!e.repeat&&(e.key==='Enter'||e.key===' ')){e.preventDefault();hero.click()}};
document.addEventListener('visibilitychange',sync);
motion.addEventListener('change',()=>{paused=motion.matches;sync()});
draw();sync();
})();
