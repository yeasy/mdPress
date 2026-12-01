package output

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// Exercise the shipped JS with real DOM, browser navigation and storage.
// The local Ollama protocol is stubbed: running the suite must not probe a
// reader's daemon, load model weights or send book text to another service.
func TestReaderAskLocalConsentAndCitations(t *testing.T) {
	ctx := newBrowser(t)
	ask, err := os.ReadFile("assets/reader_ask.js")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/reader.js" {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write(ask)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(readerAskFixture))
	}))
	defer srv.Close()

	if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/one.html"), chromedp.WaitReady(chromedp.CSS("#host"))); err != nil {
		t.Fatal(err)
	}
	check := func(script string) {
		t.Helper()
		var got string
		if err := chromedp.Do(ctx, evalInto("(async()=>{"+script+";return 'ok'})().catch(e=>String(e.stack || e))", &got,
			func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil {
			t.Fatal(err)
		}
		if got != "ok" {
			t.Fatal(got)
		}
	}
	check(`
		if (mdpressAsk.enabled() || calls.length) throw Error('inference was not opt-in');
		mdpressAsk.open(); if(calls.length) throw Error('opening settings probed the daemon');
		click('Find local models'); await until(()=>document.querySelector('select').options.length);
		if([...document.querySelector('select').options].map(o=>o.value).join() !== 'my-model:1b') throw Error('listed a cloud model');
		click('Enable local answers'); await until(()=>mdpressAsk.enabled());
		if(calls.some(c=>c.route==='chat')) throw Error('authorization sent content');
		mdpressAsk.open(); const field=document.querySelector('textarea');
		field.value='Where is the incident checklist?'; field.dispatchEvent(new Event('input'));
		document.querySelector('form').requestSubmit(); await until(()=>document.querySelector('.reader-ask-citation'));
		const link=document.querySelector('.reader-ask-citation');
		if(link.href !== location.origin+'/two.html#delivery' || !link.textContent.includes('Chapter 2') ||
		   !document.querySelector('.reader-ask-quote').textContent.includes('incident checklist')) throw Error('incorrect citation');
		if([...document.querySelectorAll('.reader-ask-answer p')].some(p=>p.textContent==='Where is the incident checklist?')) throw Error('echoed question displayed as an answer');
		if(document.querySelector('.reader-ask-answer').textContent.includes('invented')) throw Error('accepted an ungrounded claim');
		const chat=calls.find(c=>c.route==='chat');
		if(chat.body.model!=='my-model:1b:local' || chat.body.stream!==false || !chat.body.format ||
		   JSON.parse(chat.body.messages[1].content).excerpts.length>4) throw Error('unexpected request');
		field.value='next question'; field.dispatchEvent(new Event('input'));
	`)
	if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(".reader-ask-citation")),
		chromedp.WaitVisible(chromedp.CSS("body[data-page=two] .reader-ask-target"))); err != nil {
		t.Fatal(err)
	}
	check(`
		if(!mdpressAsk.canReturn() || document.querySelector('.reader-ask-target').tagName!=='P') throw Error('source location lost');
		mdpressAsk.returnToAnswer(); if(document.querySelector('textarea').value!=='next question') throw Error('draft lost');
		if(!document.querySelector('.reader-ask-answer').textContent.includes('incident checklist')) throw Error('answer lost');
		cloudNow=true; const field=document.querySelector('textarea');
		field.value='Where is the incident checklist?'; field.dispatchEvent(new Event('input'));
		document.querySelector('form').requestSubmit();
		await until(()=>document.querySelector('[role=status]').textContent.includes('local weights'));
		if(calls.some(c=>c.route==='chat')) throw Error('sent book text to cloud-backed alias');
		mdpressAsk.settings();click('Turn off and clear questions');
		if(mdpressAsk.enabled() || mdpressAsk.canReturn() || Object.keys(sessionStorage).some(k=>k.includes('ollama'))) throw Error('disconnect retained data');
		failNetwork=true;click('Find local models');await until(()=>document.querySelector('[role=status]').textContent.includes('OLLAMA_ORIGINS'));
		if(!document.querySelector('[role=status]').textContent.includes(location.origin)) throw Error('CORS recovery missing the site origin');
	`)
}

const readerAskFixture = `<!doctype html><html><body><main><h2 id="delivery">Delivery</h2><p>The incident checklist travels with the book.</p></main>
<aside id="host"></aside><script>
const host=document.querySelector('aside'), page=location.pathname.includes('two')?'two':'one';
document.body.dataset.page=page;
window.mdpressReader={bookId:'book',version:'1',root:location.origin+'/',chapterUrl:location.origin+'/'+page+'.html',
  chapterId:page,chapterTitle:page,chapterNumber:page==='two'?2:1,article:document.querySelector('main'),t:(a,b)=>a,
  openPanel:()=>{document.dispatchEvent(new Event('reader-panel-close'));host.replaceChildren();return host},
  closePanel:()=>{document.dispatchEvent(new Event('reader-panel-close'));host.replaceChildren()},
  headingFor:()=>({id:'delivery',label:'Delivery',url:location.origin+'/two.html#delivery'})};
const excerpt='Delivery The incident checklist travels with the book.';
window.__loadSearchIndex=async()=>[{t:'Introduction',f:'one.html',x:'Welcome to this handbook.'},
  {t:'Operations',f:'two.html',x:excerpt},{i:1,h:'delivery',t:'Delivery',o:0,e:excerpt.length}];
const calls=[];let cloudNow=false,failNetwork=false;
window.fetch=async(url,options)=>{
  if(!url.startsWith('http://127.0.0.1:11434/api/')||options.credentials!=='omit'||options.redirect!=='error')throw Error('unexpected endpoint or credentials');
  if(failNetwork)throw TypeError('CORS');
  const route=url.split('/').pop(),body=options.body?JSON.parse(options.body):null;
  calls.push({route,body});
  const result=route==='tags'?{models:[{name:'my-model:1b'},{name:'my-model:cloud'},{name:'innocent:latest',remote_host:'cloud'}]}:
    route==='show'?{model_info:{'general.architecture':'gemma'},capabilities:['completion'],remote_host:cloudNow?'cloud':''}:
    {message:{content:JSON.stringify({claims:[{text:'Readers get the incident checklist.',source:1,quote:'The incident checklist travels with the book.'},
      {text:'Where is the incident checklist?',source:1,quote:'incident checklist'},
      {text:'invented',source:1,quote:'A quote that never existed'}]})}};
  return {ok:true,status:200,json:async()=>result};
};
function click(text){const b=[...host.querySelectorAll('button')].find(b=>b.textContent===text);if(!b)throw Error('missing: '+text);b.click()}
async function until(f){for(let i=0;i<200;i++){if(f())return;await new Promise(r=>setTimeout(r,10))}throw Error('timeout: '+host.textContent)}
</script><script src="/reader.js"></script></body></html>`
