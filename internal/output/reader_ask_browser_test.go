package output

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
		if([...document.querySelectorAll('select option')].some(o=>o.value==='chatgpt')) throw Error('static page offered a cloud login');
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

// Most readers never ask a book anything: the question tool arrives when the
// reader reaches for it, or with the page once a model is enabled. Published
// books carry no cloud connections at all.
func TestSiteLoadsTheQuestionToolWhenNeeded(t *testing.T) {
	ctx := newBrowser(t)
	dir := browserTestSite(t)
	files, err := filepath.Glob(filepath.Join(dir, "assets", "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		script, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(script), "OpenRouter") || strings.Contains(string(script), "__mdpress_reader_ai") {
			t.Errorf("%s carries the preview's cloud connections", filepath.Base(file))
		}
	}
	var asked, missing atomic.Int32
	host := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/assets/"+readerAskFile {
			asked.Add(1)
			if missing.Load() != 0 {
				http.NotFound(w, r)
				return
			}
		}
		host.ServeHTTP(w, r)
	}))
	defer srv.Close()
	openSettings := chromedp.Evaluate[chromedp.Void](`document.getElementById('reader-settings').click()`)
	title := func(want string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](`!document.getElementById('reader-panel').hidden && document.getElementById('reader-panel-title').textContent === '`+want+`'`,
			chromedp.WithPollingTimeout(8*time.Second))
	}

	missing.Store(1)
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1400, 800),
		chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.Poll[chromedp.Void](`document.readyState === 'complete' && !!document.querySelector('.reader-bookmark')`),
	); err != nil {
		t.Fatal(err)
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("opening a page asked for the question tool %d times", n)
	}
	if err := chromedp.Do(ctx,
		openSettings,
		chromedp.Poll[chromedp.Void](`document.getElementById('reader-status').textContent.includes('Could not load')`, chromedp.WithPollingTimeout(8*time.Second)),
	); err != nil {
		t.Fatalf("a missing file was not reported: %v", err)
	}
	missing.Store(0)
	if err := chromedp.Do(ctx,
		openSettings, title("Reading assistant settings"),
		openSettings,
		chromedp.Evaluate[chromedp.Void](`(() => {
			if (!document.getElementById('reader-panel').hidden) throw Error('a second click left the settings open');
			if (!document.getElementById('reader-ask').hidden) throw Error('the question button shows without a model');
			localStorage.setItem('mdpress:reader:ollama:' + mdpressReader.bookId + ':' + mdpressReader.root, 'my-model:1b');
		})()`),
		// The button is there with the page, before the tool has arrived.
		chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.Poll[chromedp.Void](`!document.getElementById('reader-ask').hidden && !!window.mdpressAsk?.enabled()`, chromedp.WithPollingTimeout(8*time.Second)),
		chromedp.Click(chromedp.CSS("#reader-ask")), title("Ask this book"),
	); err != nil {
		t.Fatal(err)
	}
}

func TestReaderAskCloudConsentAndConnections(t *testing.T) {
	ctx := newBrowser(t)
	ask, err := os.ReadFile("assets/reader_ask.js")
	if err != nil {
		t.Fatal(err)
	}
	cloud, err := os.ReadFile("../server/assets/reader_cloud.js")
	if err != nil {
		t.Fatal(err)
	}
	fixture := strings.Replace(readerAskFixture, "<html>", "<html data-mdpress-reader-cloud>", 1)
	fixture = strings.Replace(fixture, `<script src="/reader.js">`, `<script>`+readerAskCloudMock+`</script><script src="/cloud.js"></script><script src="/reader.js">`, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/reader.js" {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write(ask)
			return
		}
		if r.URL.Path == "/cloud.js" {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write(cloud)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(fixture))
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
		if (mdpressAsk.enabled() || cloudCalls.length || calls.length) throw Error('page load accessed inference');
		mdpressAsk.settings();
		if (choice('Connection').value !== 'ollama' || cloudCalls.length || calls.length) throw Error('Ollama was not an idle default');
		change('Connection','chatgpt'); await until(()=>hasButton('Continue with ChatGPT'));
		if(cloudCalls.some(c=>c.route!=='status')) throw Error('settings initiated a sign in');
		click('Continue with ChatGPT'); await until(()=>hasButton('Cancel sign-in'));
		click('Cancel sign-in'); await until(()=>hasButton('Continue with ChatGPT'));
		if(cloudState.chatgpt.pending || cloudState.chatgpt.connected) throw Error('sign-in canceled without clearing the attempt');
		approveSignIn=true;
		click('Continue with ChatGPT'); await until(()=>choice('Model')?.value==='chatgpt-test');
		if(authURL!=='https://auth.openai.com/mock' || mdpressAsk.enabled()) throw Error('OAuth changed the active provider without model consent');
		click('Enable for this book'); await until(()=>mdpressAsk.enabled());
		localStorage.setItem('mdpress:reader:ollama:book:'+location.origin+'/', 'previous-local:1b');
		mdpressAsk.open();
		askQuestion('Where is the incident checklist?');
		await until(()=>hasButton('Send to ChatGPT'));
		if(cloudCalls.some(c=>c.route==='ask') || calls.length) throw Error('sent text before disclosure and confirmation');
		if(!host.querySelector('details').textContent.includes('The incident checklist travels with the book.')) throw Error('review did not include the actual excerpt');
		typeQuestion('Is there an incident checklist?');
		if(hasButton('Send to ChatGPT')) throw Error('editing the question did not invalidate the pending review');
		host.querySelector('form').requestSubmit(); await until(()=>hasButton('Send to ChatGPT'));
		click('Send to ChatGPT'); await until(()=>host.querySelector('.reader-ask-citation'));
		const ask=cloudCalls.find(c=>c.route==='ask').body;
		if(ask.route!=='chatgpt' || ask.accountId!=='reader-one' || ask.model!=='chatgpt-test' || ask.question!=='Is there an incident checklist?' || ask.language!=='en' ||
		   ask.excerpts.some(r=>Object.hasOwn(r,'url')) || ask.excerpts.length!==1 || calls.length) throw Error('unexpected cloud request');
		if(host.querySelector('.reader-ask-citation').href !== location.origin+'/two.html#delivery' ||
		   host.querySelector('.reader-ask-answer').textContent.includes('fabricated')) throw Error('cloud cite escaped verified book evidence');
		if(!host.textContent.includes('excerpts are sent to ChatGPT')) throw Error('cloud disclosure was not persistent');
		askQuestion('Where should I find the incident checklist?');
		await until(()=>cloudCalls.filter(c=>c.route==='ask').length===2 && host.querySelector('[role=status]').textContent==='Answer ready.');
		if(hasButton('Send to ChatGPT')) throw Error('repeated the review for an approved connection');
		mdpressAsk.settings();await until(()=>hasButton('Find models'));click('Find models');
		await until(()=>choice('Model')?.options.length===2);change('Model','chatgpt-other');click('Enable for this book');
		mdpressAsk.open();askQuestion('Could you find the incident checklist?');await until(()=>hasButton('Send to ChatGPT'));
		if(cloudCalls.filter(c=>c.route==='ask').length!==2) throw Error('a changed model inherited the previous approval');
		click('Cancel');
	`)
	check(`
		cloudState.chatgpt.accounts.push({id:'reader-two',label:'reader 2',connected:true,authorized:true});
		mdpressAsk.settings();await until(()=>choice('ChatGPT account')?.value==='reader-one');
		approveSignIn=false;
		change('ChatGPT account','');click('Continue with ChatGPT');await until(()=>hasButton('Cancel sign-in'));
		if(cloudCalls.filter(c=>c.route==='login').at(-1).body.accountId!=='') throw Error('new account sign-in used the existing account');
		click('Cancel sign-in');await until(()=>choice('ChatGPT account')?.value==='reader-one');
		if(!mdpressAsk.enabled() || cloudState.chatgpt.accountId!=='reader-one') throw Error('cancel lost the previous account or model');
		change('ChatGPT account','');click('Continue with ChatGPT');await until(()=>hasButton('Cancel sign-in'));
		delete cloudState.chatgpt.pending;
		cloudState.chatgpt.code='canceled';
		await until(()=>choice('ChatGPT account')?.value==='reader-one');
		if(!mdpressAsk.enabled()) throw Error('cancel in a second tab cleared the enabled model');
		change('ChatGPT account','reader-two');await until(()=>choice('Model')?.value==='chatgpt-test' && hasButton('Enable for this book'));
		if(cloudCalls.find(c=>c.route==='activate').body.accountId!=='reader-two' || mdpressAsk.enabled()) throw Error('switching account bypassed model selection');
		change('Model','chatgpt-other');click('Enable for this book');mdpressAsk.open();
		askQuestion('Where is the incident checklist?');await until(()=>hasButton('Send to ChatGPT'));
		if(cloudCalls.filter(c=>c.route==='ask').length!==2) throw Error('the other account inherited consent');
		click('Send to ChatGPT');await until(()=>host.querySelector('[role=status]').textContent==='Answer ready.');
		if(cloudCalls.filter(c=>c.route==='ask').at(-1).body.accountId!=='reader-two') throw Error('second account was not bound to inference');
		setChatGPTAccount('reader-one');
		askQuestion('Where is the incident checklist?');await until(()=>host.querySelector('[role=status]').textContent.includes('active ChatGPT account changed'));
		if(calls.length || host.querySelector('textarea').value!=='Where is the incident checklist?') throw Error('a stale account retried or lost the question');
		approveSignIn=true;
	`)
	check(`
		mdpressAsk.settings();change('Connection','openrouter');await until(()=>hasButton('Continue with OpenRouter'));
		click('Continue with OpenRouter');await until(()=>choice('Model')?.value==='openrouter/free');
		if(authURL!=='https://openrouter.ai/mock') throw Error('wrong OpenRouter authorization');
		click('Enable for this book');mdpressAsk.open();
		askQuestion('Where is the incident checklist?');await until(()=>hasButton('Send to OpenRouter'));
		failAsk=true;click('Send to OpenRouter');await until(()=>host.querySelector('[role=status]').textContent.includes('mock provider failed'));
		const last=cloudCalls.filter(c=>c.route==='ask').at(-1).body;
		if(last.route!=='openrouter' || last.model!=='openrouter/free' || calls.length || host.querySelector('textarea').value!=='Where is the incident checklist?') throw Error('failure fell back or lost the draft');
		mdpressAsk.settings();change('Connection','api');await until(()=>host.querySelector('input[type=password]'));
		change('Provider','gemini');host.querySelector('input[type=password]').value='only-a-fake-key';
		host.querySelector('form').requestSubmit();await until(()=>choice('Model')?.value==='gemini-test');
		if(host.querySelector('input[type=password]') || [...Object.values(localStorage),...Object.values(sessionStorage)].some(value=>value.includes('only-a-fake-key'))) throw Error('API key escaped approved request');
		click('Enable for this book');mdpressAsk.open();
		if(host.querySelector('textarea').value!=='Where is the incident checklist?') throw Error('connection changed the draft');
		host.querySelector('form').requestSubmit();await until(()=>hasButton('Send to Gemini'));
		failAsk=false;click('Send to Gemini');await until(()=>host.querySelector('[role=status]').textContent==='Answer ready.');
		const api=cloudCalls.filter(c=>c.route==='ask').at(-1).body;
		if(api.route!=='api' || api.provider!=='gemini' || api.model!=='gemini-test' || Object.hasOwn(api,'key')) throw Error('API provider was not bound to the reviewed request');
		const key=cloudCalls.find(c=>c.route==='key').body;
		if(key.provider!=='gemini' || key.key!=='only-a-fake-key' || new Set(cloudCalls.map(c=>c.session)).size!==1) throw Error('connection was not scoped to one browser session');
		mdpressAsk.settings(); await until(()=>hasButton('Disconnect'));click('Disconnect'); await until(()=>!mdpressAsk.enabled());
		if(calls.length) throw Error('disconnect silently fell back to Ollama');
		change('Connection','ollama');click('Use saved local model');
		if(!mdpressAsk.enabled() || calls.length) throw Error('an explicit return to Ollama lost its earlier configuration');
		cloudState.chatgpt.accounts.find(p=>p.id==='reader-one').authorized=false;
		setChatGPTAccount('reader-one');
		change('Connection','chatgpt');await until(()=>hasButton('Continue with ChatGPT') && hasButton('Disconnect'));
		if(hasButton('Find models')) throw Error('ChatGPT with declined plan use could still access its models');
		click('Disconnect');await until(()=>host.querySelector('[role=status] a'));
		if(cloudState.chatgpt.connected || !choice('ChatGPT account').textContent.includes('reader (signed out)') ||
		   !host.querySelector('[role=status]').textContent.includes('Remote disconnect could not be confirmed')) throw Error('signed-out account or revocation warning lost');
		click('Continue with ChatGPT');await until(()=>choice('Model')?.value==='chatgpt-test');
		if(cloudCalls.filter(c=>c.route==='login').at(-1).body.accountId!=='reader-one') throw Error('signing in again did not use the remembered account ID');
	`)
}

const readerAskCloudMock = `
const cloudCalls=[]; let authURL='', approveSignIn=false, failAsk=false, loginAccount='';
const cloudState={chatgpt:{},openrouter:{},api:{}};
function setChatGPTAccount(id){
  const profile=cloudState.chatgpt.accounts.find(p=>p.id===id);
  cloudState.chatgpt={accounts:cloudState.chatgpt.accounts,connected:profile.connected,authorized:profile.authorized,account:profile.label,accountId:id};
}
const fetchOllama=window.fetch;
window.open=()=>({opener:window,close(){},location:{replace(url){
  authURL=url;
  if (approveSignIn) {
    const route = url.startsWith('https://auth.openai.com')?'chatgpt':'openrouter';
    if(route==='chatgpt') {
      const id=loginAccount||'reader-one';
      const profiles=cloudState.chatgpt.accounts||=[];
      const profile=profiles.find(p=>p.id===id);
      if(profile) Object.assign(profile,{connected:true,authorized:true});
      else profiles.push({id,label:'reader',connected:true,authorized:true});
      setChatGPTAccount(id);
    } else cloudState[route]={connected:true, account:'reader'};
  }
}}});
window.fetch=async (url,opts)=>{
  if(!url.startsWith('/__mdpress_reader_ai/')) return fetchOllama(url,opts);
  const session=opts.headers['X-Mdpress-Reader'];
  const body=opts.body?JSON.parse(opts.body):null;
  if(!/^[a-f0-9]{64}$/.test(session)||opts.credentials!=='omit'||opts.redirect!=='error'||opts.cache!=='no-store'||
     opts.referrerPolicy!=='no-referrer'||(body&&opts.headers['Content-Type']!=='application/json')) throw Error('cloud request has unsafe metadata');
  const route=url.split('/').pop();
  cloudCalls.push({route,body,session});
  const reply=(data,status=200)=>({ok:status===200,status,json:async()=>data});
  if(route==='status') return reply(structuredClone(cloudState));
  if(route==='login'){
    loginAccount=body.accountId;
    cloudState[body.route].pending=true;
    delete cloudState[body.route].code;
    return reply({url:(body.route==='chatgpt'?'https://auth.openai.com':'https://openrouter.ai')+'/mock'});
  }
  if(route==='cancel'){
    delete cloudState[body.route].pending;
    cloudState[body.route].code='canceled';
    return reply({});
  }
  if(route==='activate'){
    const selected=cloudState.chatgpt.accounts.find(p=>p.id===body.accountId);
    if(body.route!=='chatgpt'||!selected?.connected||!selected.authorized) throw Error('invalid account activation');
    setChatGPTAccount(body.accountId);
    return reply({});
  }
  if(body?.route==='chatgpt' && body.accountId!==cloudState.chatgpt.accountId) return reply({code:'account_changed'},409);
  if(route==='disconnect'){
    if(body.route==='chatgpt'){
      const profile=cloudState.chatgpt.accounts.find(p=>p.id===body.accountId);
      Object.assign(profile,{connected:false,authorized:false});
      setChatGPTAccount(profile.id);
      return reply({revocationUnconfirmed:true});
    }
    cloudState[body.route]={};return reply({});
  }
  if(route==='models') return reply(body.route==='chatgpt'?{models:[{id:'chatgpt-test'},{id:'chatgpt-other'}]}:
    {models:[{id:'openrouter/paid'},{id:'openrouter/free'}], defaultModel:'openrouter/free'});
  if(route==='key'){
    cloudState.api={connected:true,provider:body.provider};return reply({models:[{id:'gemini-test'}]});
  }
  if(route==='ask') return failAsk?reply({error:'mock provider failed'},503):reply({answer:JSON.stringify({claims:[
    {text:'There is a checklist.',source:1,quote:'The incident checklist travels with the book.',url:'https://example.com/escape'},
    {text:'fabricated',source:1,quote:'not a real excerpt'}]})});
  throw Error('unexpected cloud endpoint');
};
function hasButton(text){return [...host.querySelectorAll('button')].some(b=>b.textContent===text&&!b.disabled)}
function choice(title){return [...host.querySelectorAll('select')].find(s=>s.parentElement.firstChild.textContent===title)}
function change(title,value){const select=choice(title);select.value=value;select.dispatchEvent(new Event('change'))}
function typeQuestion(question){const field=host.querySelector('textarea');field.value=question;field.dispatchEvent(new Event('input'))}
function askQuestion(question){typeQuestion(question);host.querySelector('form').requestSubmit()}
`

const readerAskFixture = `<!doctype html><html><body><main><h2 id="delivery">Delivery</h2><p>The incident checklist travels with the book.</p></main>
<aside id="host"></aside><script>
const host=document.querySelector('aside'), page=location.pathname.includes('two')?'two':'one';
document.body.dataset.page=page;
window.mdpressReader={bookId:'book',version:'1',askKeys:{local:'mdpress:reader:ollama:book:'+location.origin+'/',cloud:'mdpress:reader:cloud:book:book:'+location.origin+'/'},root:location.origin+'/',chapterUrl:location.origin+'/'+page+'.html',
  chapterId:page,chapterTitle:page,chapterNumber:page==='two'?2:1,article:document.querySelector('main'),show:(el,how)=>el.scrollIntoView(how),t:(a,b)=>a,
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
