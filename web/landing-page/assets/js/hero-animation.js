(()=>{
const hero=document.querySelector('.pic'),svg=hero.querySelector('svg'),icon=hero.querySelector('#playIcon'),motion=matchMedia('(prefers-reduced-motion: reduce)');
let paused=motion.matches,hover=false;
function sync(){
 const stopped=paused||hover;
 if(stopped||document.hidden)svg.pauseAnimations();else svg.unpauseAnimations();
 icon.textContent=stopped?'▶':'Ⅱ';
 hero.setAttribute('aria-pressed',String(stopped));
 hero.title=stopped?'กดเพื่อเล่นต่อ':'แตะเพื่อหยุดชั่วคราว';
}
hero.onpointerenter=e=>{if(e.pointerType==='mouse'){hover=true;sync()}};
hero.onpointerleave=e=>{if(e.pointerType==='mouse'){hover=false;sync()}};
hero.onclick=()=>{paused=!(paused||hover);hover=false;sync()};
hero.onkeydown=e=>{if(!e.repeat&&(e.key==='Enter'||e.key===' ')){e.preventDefault();hero.click()}};
document.addEventListener('visibilitychange',sync);
motion.addEventListener('change',()=>{paused=motion.matches;sync()});
sync();
})();
