<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getRawFileUrl, type FileMeta } from '@/api/client'
import type { SearchOptions, SearchStatus } from '@/types/search'

const props = defineProps<{
  meta: FileMeta
  searchOptions?: SearchOptions
  searchActive?: boolean
}>()

const emit = defineEmits<{
  (e: 'fallback-code'): void
  (e: 'search-status', status: SearchStatus): void
}>()

const MAX_HTML_BYTES = 5 * 1024 * 1024

const SANDBOX_CSP = [
  "default-src 'none'",
  "script-src 'unsafe-inline' 'unsafe-eval' blob: data:",
  "style-src 'unsafe-inline' blob: data:",
  'img-src data: blob: https: http:',
  'font-src data: blob:',
  'media-src data: blob:',
  'child-src blob:',
  "object-src 'none'",
  "base-uri 'none'",
].join('; ')

const srcdoc = ref('')
const loading = ref(true)
const errorMsg = ref('')
const oversized = ref(false)
const iframeRef = ref<HTMLIFrameElement | null>(null)
const iframeLoaded = ref(false)
let channelToken = ''
let currentTotal = 0
let currentIdx = 0

function buildSandboxSearchBridge(token: string): string {
  const safeToken = JSON.stringify(token)
  return `<style data-lp-search>
::highlight(lp-search-all){background-color:#fde047;color:#0f172a;}
::highlight(lp-search-active){background-color:#ea580c;color:#ffffff;}
mark.lp-hl-mark{background-color:#fde047;color:#0f172a;border-radius:2px;padding:0;}
mark.lp-hl-mark.lp-hl-mark-active{background-color:#ea580c;color:#ffffff;}
</style><script data-lp-search>(function(){
var TOKEN=${safeToken};
var BLOCKS={ADDRESS:1,ARTICLE:1,ASIDE:1,BLOCKQUOTE:1,CAPTION:1,DD:1,DIV:1,DL:1,DT:1,FIGCAPTION:1,FIGURE:1,FOOTER:1,H1:1,H2:1,H3:1,H4:1,H5:1,H6:1,HEADER:1,LI:1,MAIN:1,NAV:1,OL:1,P:1,PRE:1,SECTION:1,TABLE:1,TD:1,TH:1,TR:1,UL:1};
var SKIP={SCRIPT:1,STYLE:1,NOSCRIPT:1,TEXTAREA:1,INPUT:1,SELECT:1,OPTION:1};
var WORD_RE=/[\\p{L}\\p{N}_]/u;
var CJK_RE=/[\\p{Script=Han}\\p{Script=Hiragana}\\p{Script=Katakana}\\p{Script=Hangul}]/u;
var COMB_RE=/\\p{M}+/gu;
var ranges=[],marks=[],activeIdx=-1,lastSig='';
function normUnit(u,cs,md){var o=md?u:u.normalize('NFD').replace(COMB_RE,'');return cs?o:o.toLowerCase();}
function buildMap(raw,cs,md){
  if(cs&&md){var s=[],e=[];for(var i=0;i<raw.length;i++){s.push(i);e.push(i+1);}return{n:raw,s:s,e:e};}
  var n='',s=[],e=[];
  for(var i=0;i<raw.length;){var cp=raw.codePointAt(i),st=cp>0xffff?2:1,ns=normUnit(raw.slice(i,i+st),cs,md);for(var j=0;j<ns.length;j++){s.push(i);e.push(i+st);}n+=ns;i+=st;}
  return{n:n,s:s,e:e};
}
function findMatches(raw,opts){
  if(!raw||!opts||!opts.query)return[];
  var q='';for(var i=0;i<opts.query.length;){var cp=opts.query.codePointAt(i),st=cp>0xffff?2:1;q+=normUnit(opts.query.slice(i,i+st),opts.caseSensitive,opts.matchDiacritics);i+=st;}
  if(!q)return[];
  var m=buildMap(raw,opts.caseSensitive,opts.matchDiacritics),out=[],from=0;
  while(from<=m.n.length-q.length){
    var idx=m.n.indexOf(q,from);if(idx===-1)break;
    var os=m.s[idx],oe=m.e[idx+q.length-1];
    if(os!==undefined&&oe!==undefined&&oe>os){
      var ok=true;
      if(opts.wholeWord){
        var lc=os>0?raw[os-1]:'',rc=oe<raw.length?raw[oe]:'',fc=raw[os]||'',ec=raw[oe-1]||'';
        if(lc&&WORD_RE.test(lc)&&!CJK_RE.test(lc)&&!CJK_RE.test(fc))ok=false;
        if(ok&&rc&&WORD_RE.test(rc)&&!CJK_RE.test(rc)&&!CJK_RE.test(ec))ok=false;
      }
      if(ok){out.push({start:os,end:oe});from=idx+Math.max(1,q.length);continue;}
    }
    from=idx+1;
  }
  return out;
}
function clearAll(){
  if(typeof CSS!=='undefined'&&CSS.highlights){CSS.highlights.delete('lp-search-all');CSS.highlights.delete('lp-search-active');}
  var ms=document.querySelectorAll('mark[data-lp-hl]');
  var parents=[];
  ms.forEach(function(mk){if(mk.parentNode){if(parents.indexOf(mk.parentNode)===-1)parents.push(mk.parentNode);mk.parentNode.replaceChild(document.createTextNode(mk.textContent||''),mk);}});
  parents.forEach(function(p){p.normalize();});
  ranges=[];marks=[];
}
function paint(ha){
  if(typeof CSS!=='undefined'&&CSS.highlights&&typeof Highlight!=='undefined'){
    CSS.highlights.delete('lp-search-all');CSS.highlights.delete('lp-search-active');
    if(ranges.length===0)return;
    if(ha){var hAll=new Highlight();hAll.priority=0;ranges.forEach(function(r){hAll.add(r);});CSS.highlights.set('lp-search-all',hAll);}
    if(activeIdx>=0&&activeIdx<ranges.length){var hAct=new Highlight(ranges[activeIdx]);hAct.priority=1;CSS.highlights.set('lp-search-active',hAct);}
  }else{
    marks.forEach(function(grp,i){var act=i===activeIdx;grp.forEach(function(el){el.classList.toggle('lp-hl-mark-active',act);el.style.backgroundColor=!ha&&!act?'transparent':'';el.style.color=!ha&&!act?'inherit':'';});});
  }
}
function scrollActive(){
  if(activeIdx<0)return;
  if(typeof CSS!=='undefined'&&CSS.highlights&&ranges[activeIdx]){
    var el=ranges[activeIdx].startContainer.parentElement;
    if(el&&el.scrollIntoView)el.scrollIntoView({block:'center',behavior:'smooth'});
  }else if(marks[activeIdx]&&marks[activeIdx][0]){
    marks[activeIdx][0].scrollIntoView({block:'center',behavior:'smooth'});
  }
}
function runSearch(opts){
  clearAll();
  if(!opts||!opts.query){activeIdx=-1;return;}
  if(!document.body){activeIdx=-1;return;}
  var w=document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT),bMap=new Map();
  for(var n=w.nextNode();n;n=w.nextNode()){
    if(!n.nodeValue)continue;
    var skip=false,c=n.parentElement;
    while(c&&c!==document.body){if(SKIP[c.tagName]){skip=true;break;}c=c.parentElement;}
    if(skip)continue;
    var host=document.body;c=n.parentElement;
    while(c&&c!==document.body){if(BLOCKS[c.tagName]){host=c;break;}c=c.parentElement;}
    var arr=bMap.get(host);if(!arr){arr=[];bMap.set(host,arr);}arr.push(n);
  }
  bMap.forEach(function(nodes){
    var text='',segs=[];
    nodes.forEach(function(nd){var v=nd.nodeValue||'';if(!v)return;var st=text.length;text+=v;segs.push({node:nd,start:st,end:text.length});});
    if(!text)return;
    findMatches(text,opts).forEach(function(m){
      var sPos=null,ePos=null;
      for(var i=0;i<segs.length;i++){if(m.start<segs[i].end){sPos={n:segs[i].node,o:Math.max(0,m.start-segs[i].start)};break;}}
      for(var i=0;i<segs.length;i++){if(m.end<=segs[i].end){ePos={n:segs[i].node,o:Math.min(segs[i].node.length,m.end-segs[i].start)};break;}}
      if(sPos&&ePos){var r=document.createRange();r.setStart(sPos.n,sPos.o);r.setEnd(ePos.n,ePos.o);ranges.push(r);}
    });
  });
  if(!(typeof CSS!=='undefined'&&CSS.highlights&&typeof Highlight!=='undefined')){
    var sliceMap=new Map();
    ranges.forEach(function(rg,mi){
      if(rg.commonAncestorContainer.nodeType===3){
        var t=rg.commonAncestorContainer,a=sliceMap.get(t)||[];a.push({s:rg.startOffset,e:rg.endOffset,i:mi});sliceMap.set(t,a);
      }else{
        var tw=document.createTreeWalker(rg.commonAncestorContainer,NodeFilter.SHOW_TEXT);
        for(var nd=tw.nextNode();nd;nd=tw.nextNode()){
          if(!rg.intersectsNode(nd))continue;
          var s=nd===rg.startContainer?rg.startOffset:0,e=nd===rg.endContainer?rg.endOffset:nd.length;
          if(e>s){var a=sliceMap.get(nd)||[];a.push({s:s,e:e,i:mi});sliceMap.set(nd,a);}
        }
      }
    });
    sliceMap.forEach(function(sl,nd){
      var raw=nd.nodeValue||'';sl.sort(function(a,b){return a.s-b.s;});
      var fg=document.createDocumentFragment(),cur=0;
      sl.forEach(function(x){
        if(x.s<cur)return;if(x.s>cur)fg.append(raw.slice(cur,x.s));
        var mk=document.createElement('mark');mk.className='lp-hl-mark';mk.setAttribute('data-lp-hl',String(x.i));mk.textContent=raw.slice(x.s,x.e);
        fg.append(mk);if(!marks[x.i])marks[x.i]=[];marks[x.i].push(mk);cur=x.e;
      });
      if(cur<raw.length)fg.append(raw.slice(cur));
      nd.replaceWith(fg);
    });
  }
  activeIdx=ranges.length>0?0:-1;
  paint(opts.highlightAll!==false);
  scrollActive();
}
function reply(){
  window.parent.postMessage({type:'lp-search-result',token:TOKEN,total:ranges.length,currentIndex:ranges.length>0&&activeIdx>=0?activeIdx+1:0},'*');
}
window.addEventListener('message',function(ev){
  var d=ev.data;if(!d||d.token!==TOKEN)return;
  if(d.type==='lp-search'){
    var o=d.options||{},sig=JSON.stringify([o.query,o.caseSensitive,o.matchDiacritics,o.wholeWord]);
    if(sig!==lastSig){lastSig=sig;runSearch(o);}else{paint(o.highlightAll!==false);}
    reply();
  }else if(d.type==='lp-search-step'&&ranges.length>0){
    activeIdx=(activeIdx+d.delta+ranges.length)%ranges.length;
    paint(d.highlightAll!==false);scrollActive();reply();
  }
});
})();<' + '/script>`
}

function injectSandboxCsp(rawHtml: string, token: string): string {
  const cspMeta = `<meta http-equiv="Content-Security-Policy" content="${SANDBOX_CSP}">`
  const bridge = buildSandboxSearchBridge(token)
  const tokenRegex = /<!--[\s\S]*?-->|<head\b[^>]*>|<html\b[^>]*>/gi
  let htmlTagEnd = -1
  let withCsp = ''

  for (let match = tokenRegex.exec(rawHtml); match !== null; match = tokenRegex.exec(rawHtml)) {
    const tokenStr = match[0]
    if (tokenStr.startsWith('<!--')) continue
    if (/^<head\b/i.test(tokenStr)) {
      const insertPos = match.index + tokenStr.length
      withCsp = rawHtml.slice(0, insertPos) + cspMeta + rawHtml.slice(insertPos)
      break
    }
    if (htmlTagEnd === -1 && /^<html\b/i.test(tokenStr)) {
      htmlTagEnd = match.index + tokenStr.length
    }
  }

  if (!withCsp) {
    if (htmlTagEnd !== -1) {
      withCsp = rawHtml.slice(0, htmlTagEnd) + `<head>${cspMeta}</head>` + rawHtml.slice(htmlTagEnd)
    } else {
      withCsp = `<!doctype html><html><head><meta charset="utf-8">${cspMeta}</head><body>${rawHtml}</body></html>`
    }
  }

  if (/<\/body>/i.test(withCsp)) {
    return withCsp.replace(/<\/body>/i, bridge + '</body>')
  }
  return withCsp + bridge
}

async function loadHtml() {
  loading.value = true
  errorMsg.value = ''
  oversized.value = false
  iframeLoaded.value = false
  srcdoc.value = ''
  currentTotal = 0
  currentIdx = 0
  channelToken = `${Date.now()}-${Math.random().toString(36).slice(2)}`

  if (props.meta.size > MAX_HTML_BYTES) {
    oversized.value = true
    loading.value = false
    emit('search-status', { supported: false, unsupportedHint: '超大 HTML 文件请切换源码视图后检索', total: 0, currentIndex: 0 })
    return
  }

  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`加载 HTML 失败 (HTTP ${res.status})`)
    const htmlText = await res.text()
    srcdoc.value = injectSandboxCsp(htmlText, channelToken)
    emit('search-status', { supported: true, total: 0, currentIndex: 0 })
  } catch (err: any) {
    errorMsg.value = err?.message || 'HTML 加载失败'
  } finally {
    loading.value = false
  }
}

function postSearchToIframe() {
  if (!iframeLoaded.value || !iframeRef.value?.contentWindow || !channelToken) return
  iframeRef.value.contentWindow.postMessage(
    {
      type: 'lp-search',
      token: channelToken,
      options: props.searchOptions ? { ...props.searchOptions } : { query: '' },
    },
    '*'
  )
}

function onIframeLoad() {
  iframeLoaded.value = true
  postSearchToIframe()
}

function onWindowMessage(ev: MessageEvent) {
  if (ev.source !== iframeRef.value?.contentWindow) return
  const d = ev.data
  if (!d || d.token !== channelToken || d.type !== 'lp-search-result') return
  currentTotal = Number(d.total) || 0
  currentIdx = Number(d.currentIndex) || 0
  emit('search-status', {
    supported: true,
    total: currentTotal,
    currentIndex: currentIdx,
  })
}

function searchNext() {
  if (!iframeLoaded.value || !iframeRef.value?.contentWindow || currentTotal === 0) return
  iframeRef.value.contentWindow.postMessage(
    {
      type: 'lp-search-step',
      token: channelToken,
      delta: 1,
      highlightAll: props.searchOptions?.highlightAll ?? true,
    },
    '*'
  )
}

function searchPrev() {
  if (!iframeLoaded.value || !iframeRef.value?.contentWindow || currentTotal === 0) return
  iframeRef.value.contentWindow.postMessage(
    {
      type: 'lp-search-step',
      token: channelToken,
      delta: -1,
      highlightAll: props.searchOptions?.highlightAll ?? true,
    },
    '*'
  )
}

defineExpose({
  searchNext,
  searchPrev,
})

onMounted(() => {
  window.addEventListener('message', onWindowMessage)
  void loadHtml()
})
watch(() => props.meta.id, loadHtml)
watch(
  () => [
    props.searchOptions?.query,
    props.searchOptions?.highlightAll,
    props.searchOptions?.caseSensitive,
    props.searchOptions?.matchDiacritics,
    props.searchOptions?.wholeWord,
  ],
  () => {
    postSearchToIframe()
  }
)
onBeforeUnmount(() => {
  window.removeEventListener('message', onWindowMessage)
})
</script>

<template>
  <div class="h-full w-full flex flex-col bg-slate-50">
    <div v-if="loading" class="flex-1 flex items-center justify-center text-sm text-slate-500">
      正在受限沙箱中渲染网页...
    </div>

    <div v-else-if="oversized" class="flex-1 flex flex-col items-center justify-center p-6 text-center gap-3">
      <p class="text-sm text-slate-700">HTML 文件超过 5MB，为避免页面卡顿已跳过网页渲染。</p>
      <button
        type="button"
        class="rounded-lg bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 cursor-pointer"
        @click="emit('fallback-code')"
      >
        切换源码视图
      </button>
    </div>

    <div v-else-if="errorMsg" class="flex-1 flex items-center justify-center text-sm text-red-600">
      {{ errorMsg }}
    </div>

    <iframe
      v-else
      ref="iframeRef"
      sandbox="allow-scripts allow-forms"
      referrerpolicy="no-referrer"
      allow="camera 'none'; microphone 'none'; geolocation 'none'"
      :srcdoc="srcdoc"
      class="w-full flex-1 border-0 bg-white"
      title="Sandboxed HTML Preview"
      @load="onIframeLoad"
    />
  </div>
</template>
