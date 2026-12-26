(() => {
 const el = document.documentElement, theme = document.getElementById('theme'), zh=el.lang.startsWith('zh');
 function apply(dark) {el.dataset.theme=dark?'dark':'light';theme.setAttribute('aria-pressed', String(dark));theme.textContent=zh?(dark?'亮色':'暗色'):(dark?'Light':'Dark');}
 try {const saved=localStorage.getItem('wp-recipient-theme');apply(saved ? saved==='dark' : matchMedia('(prefers-color-scheme:dark)').matches);} catch {}
 theme.onclick=()=>{const dark=el.dataset.theme!=='dark';apply(dark);try{localStorage.setItem('wp-recipient-theme',el.dataset.theme)}catch{}};
 for(const b of document.querySelectorAll('[data-copy]')){b.onclick=async()=>{let value=b.dataset.copy;if(b.dataset.kind==='curl'){const u=new URL(value, location.origin);value="curl --fail --location --output artifact '"+u.href.replaceAll("'","'%27'")+"'"};try{await navigator.clipboard.writeText(value);document.querySelector('[role=status]').textContent=zh?'已复制':'Copied';}catch{document.querySelector('[role=status]').textContent=value;}}}
 const t=document.querySelector('time[datetime]');if(t){const tick=()=>{const mins=Math.ceil((Date.parse(t.dateTime)-Date.now())/60000);document.getElementById('remaining').textContent=mins<=0?(zh?'已过期':'Expired'):new Intl.RelativeTimeFormat(zh?'zh':'en').format(mins<60?mins:Math.ceil(mins/60),mins<60?'minute':'hour')};tick();setInterval(tick,60000)}
})();