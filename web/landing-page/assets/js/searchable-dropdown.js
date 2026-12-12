function picker(id,label,names){
const prov=q('#'+id), list=q('#'+id+'s'), toggle=prov.parentElement.querySelector('button');
let pos=-1,shown=[];
function expand(on){list.hidden=!on;for(const el of [prov,toggle])el.setAttribute('aria-expanded',String(on));prov.removeAttribute('aria-activedescendant');pos=-1}
function showNames(term=''){
shown=names.filter(n=>n.includes(term.trim()));
list.innerHTML=shown.map((n,i)=>'<div role="option" aria-selected="false" id="'+id+'-'+i+'" data-i="'+i+'">'+n+'</div>').join('')||'<div role="status">ไม่พบ'+label+'</div>';
expand(true);list.scrollTop=0
}
function checkName(){prov.setCustomValidity(!prov.value||names.includes(prov.value.trim())?'':'กรุณาเลือก'+label+'จากรายการ')}
function choose(i){prov.value=shown[i];checkName();out.textContent='';expand(false)}
prov.oninput=()=>{checkName();showNames(prov.value)};
prov.onfocus=()=>{showNames();prov.select()};
prov.onclick=()=>{if(list.hidden){showNames();prov.select()}};
toggle.onmousedown=e=>e.preventDefault();
toggle.onclick=()=>{if(list.hidden){prov.focus();showNames();prov.select()}else expand(false)};
list.onmousedown=e=>e.preventDefault();
list.onclick=e=>{if(e.target.dataset.i!==undefined)choose(+e.target.dataset.i)};
document.addEventListener('pointerdown',e=>{if(!prov.parentElement.contains(e.target))expand(false)});
prov.parentElement.onfocusout=e=>{if(e.relatedTarget&&!prov.parentElement.contains(e.relatedTarget))expand(false)};
prov.onkeydown=e=>{
if(e.isComposing)return;
if(e.key==='Escape'||e.key==='Tab'){expand(false);return}
if(e.key==='Enter'&&!list.hidden){if(pos>=0||shown.length===1){e.preventDefault();choose(Math.max(pos,0))}else expand(false);return}
if(!['ArrowDown','ArrowUp'].includes(e.key))return;
e.preventDefault();if(list.hidden)showNames();if(!shown.length)return;
if(pos>=0)list.children[pos].setAttribute('aria-selected','false');
pos=e.key==='ArrowDown'?Math.min(pos+1,shown.length-1):pos<0?shown.length-1:Math.max(0,pos-1);
const item=list.children[pos];item.setAttribute('aria-selected','true');prov.setAttribute('aria-activedescendant',item.id);
if(item.offsetTop<list.scrollTop)list.scrollTop=item.offsetTop;
else if(item.offsetTop+item.offsetHeight>list.scrollTop+list.clientHeight)list.scrollTop=item.offsetTop+item.offsetHeight-list.clientHeight
};
f.addEventListener('reset',()=>{prov.setCustomValidity('');expand(false)});
}
picker('province','จังหวัด',["กระบี่", "กรุงเทพมหานคร", "กาญจนบุรี", "กาฬสินธุ์", "กำแพงเพชร", "ขอนแก่น", "จันทบุรี", "ฉะเชิงเทรา", "ชลบุรี", "ชัยนาท", "ชัยภูมิ", "ชุมพร", "เชียงราย", "เชียงใหม่", "ตรัง", "ตราด", "ตาก", "นครนายก", "นครปฐม", "นครพนม", "นครราชสีมา", "นครศรีธรรมราช", "นครสวรรค์", "นนทบุรี", "นราธิวาส", "น่าน", "บึงกาฬ", "บุรีรัมย์", "ปทุมธานี", "ประจวบคีรีขันธ์", "ปราจีนบุรี", "ปัตตานี", "พระนครศรีอยุธยา", "พะเยา", "พังงา", "พัทลุง", "พิจิตร", "พิษณุโลก", "เพชรบุรี", "เพชรบูรณ์", "แพร่", "ภูเก็ต", "มหาสารคาม", "มุกดาหาร", "แม่ฮ่องสอน", "ยโสธร", "ยะลา", "ร้อยเอ็ด", "ระนอง", "ระยอง", "ราชบุรี", "ลพบุรี", "ลำปาง", "ลำพูน", "เลย", "ศรีสะเกษ", "สกลนคร", "สงขลา", "สตูล", "สมุทรปราการ", "สมุทรสงคราม", "สมุทรสาคร", "สระแก้ว", "สระบุรี", "สิงห์บุรี", "สุโขทัย", "สุพรรณบุรี", "สุราษฎร์ธานี", "สุรินทร์", "หนองคาย", "หนองบัวลำภู", "อ่างทอง", "อำนาจเจริญ", "อุดรธานี", "อุตรดิตถ์", "อุทัยธานี", "อุบลราชธานี"]);
picker('sector','สาขาหลัก',["พืชสวนและเรือนเพาะชำ", "นาข้าวและพืชไร่", "โรงเรือนและไฮโดรโปนิกส์", "เพาะเห็ด", "ปศุสัตว์และโคนม", "สัตว์ปีก", "เลี้ยงปลา", "เลี้ยงกุ้ง", "เพาะเลี้ยงสัตว์น้ำอื่น ๆ", "เลี้ยงผึ้งและแมลง", "เกษตรผสมผสาน", "เครื่องจักร น้ำ และพลังงาน", "เก็บเกี่ยว แปรรูป และขนส่ง", "ต้นทุนและการขาย", "อื่น ๆ"]);
