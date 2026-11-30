package system

const panelHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Codex Orchestrator</title>
<style nonce="PANEL_TOKEN">
:root{color-scheme:dark;font:15px system-ui,sans-serif;background:#0b101b;color:#e6edf7}*{box-sizing:border-box}[hidden]{display:none!important}body{margin:0}header{padding:24px 32px;border-bottom:1px solid #253048;display:flex;align-items:center;justify-content:space-between;gap:16px}h1{font-size:22px;margin:0}small,.muted{color:#98a8c2}main{max-width:1320px;padding:24px;margin:auto}.actions,nav{display:flex;gap:9px;flex-wrap:wrap}button,input,select,textarea{font:inherit;border:1px solid #33445f;border-radius:8px;background:#18243a;color:#e6edf7;padding:10px 13px}button{cursor:pointer}button:hover,button.active{border-color:#79abff;background:#243959}button:disabled{opacity:.45;cursor:default}.primary{background:#285cd5}nav{margin:22px 0}.stats{display:grid;grid-template-columns:repeat(4,1fr);gap:14px}.stat,.card{border:1px solid #253048;background:#111a2b;border-radius:12px;padding:18px}.stat b{font-size:30px;display:block;margin-top:7px}.card{margin:12px 0}.row{display:flex;justify-content:space-between;gap:18px;align-items:center}.badge{border-radius:20px;padding:5px 10px;background:#26344b;font-size:12px}.waiting,.changes{background:#654716;color:#ffd994}.running,.publishing{background:#153c72;color:#aad1ff}.passed,.completed{background:#164f39;color:#abefcd}h2{font-size:18px;margin:0 0 10px}h3{font-size:16px;margin:0}.detail{white-space:pre-wrap;overflow-wrap:anywhere;color:#c2cee0;line-height:1.6;margin:12px 0}a{color:#99beff}.grid{display:grid;grid-template-columns:repeat(2,1fr);gap:15px}label{display:grid;gap:7px}textarea{width:100%;min-height:90px}.notice{padding:14px;border:1px solid #465778;background:#18263e;border-radius:9px;margin:14px 0}#toast{position:sticky;top:8px;z-index:2;display:none}#search{width:100%;margin-bottom:12px}.event{border-bottom:1px solid #243149;padding:14px 0}.mono{font:12px ui-monospace,monospace;overflow-wrap:anywhere}footer{padding:22px 0;color:#7e90af;font-size:12px}@media(max-width:720px){header{padding:18px;align-items:flex-start;flex-direction:column}.stats{grid-template-columns:repeat(2,1fr)}.grid{grid-template-columns:1fr}.row{align-items:flex-start;flex-direction:column}main{padding:16px}}
</style></head><body><header><div><h1>Codex Orchestrator</h1><small id="environmentLabel">Tasks, agents, and operations</small></div><div class="actions"><button id="check">Check board</button><button id="pause">Pause scheduling</button><span id="health" class="badge">Connecting</span></div></header><main><div id="toast" class="notice"></div><section class="stats" id="stats"></section><nav id="nav"></nav><section id="content"></section><footer>Local operator dashboard. Credentials and raw agent conversations are never shown. Active work finishes when scheduling is paused.</footer></main>
<script nonce="PANEL_TOKEN">
const token='PANEL_TOKEN';let state={jobs:{},events:[]},tab='Tasks',search='',configDirty=false,activity={},drafts={},selectedLog=null,environments={profiles:[]},environmentDraft={},login={status:'idle'},accounts=[],refreshing=false,accountsChecked=0,selectedEnvironment=null,editingEnvironment=null,environmentSaving=false;const query=new URLSearchParams(location.search);selectedEnvironment=query.get("environment");if(['Agents','Environments'].includes(query.get('tab')))tab=query.get('tab');if(query.get('task'))selectedLog={id:query.get('task'),role:query.get('role')||'executor'};
function el(tag,cls,text){const n=document.createElement(tag);if(cls)n.className=cls;if(text!==undefined)n.textContent=text;return n}
function toast(text){const n=document.getElementById('toast');n.textContent=text;n.style.display='block';setTimeout(()=>n.style.display='none',12000)}
async function api(path,body){const r=await fetch(path,{method:body?'POST':'GET',headers:{'X-Panel-Token':token,'Content-Type':'application/json'},body:body?JSON.stringify(body):undefined});if(!r.ok)throw Error(await r.text());if(r.status===202){toast(await r.text());return {queued:true}}return r.json()}
async function command(action,id,text,patch){try{const r=await api('/api/command',{action:action,id:id||'',text:text||'',patch:patch||null});toast(r.queued?'Command queued':'Request accepted');await refresh()}catch(e){toast(e.message)}}
function button(text,fn,cls){const n=el('button',cls,text);n.onclick=fn;return n}
function date(v){return !v||v.startsWith('0001')?'Not recorded':new Date(v).toLocaleString()}
function elapsed(v){if(!v||v.startsWith('0001'))return 'Start time not recorded';return Math.max(0,Math.floor((Date.now()-Date.parse(v))/60000))+' min elapsed'}
function stage(j){const n=el('span','badge '+j.stage,j.stage);return n}
function jobs(){return Object.values(state.jobs||{}).filter(j=>j.id!=='manager')}
const expandedDetails=new Set();let renderDeferred=false,pointerDown=false;
function rememberDetails(root=document){root.querySelectorAll('details[data-ui-key]').forEach(n=>{if(n.open)expandedDetails.add(n.dataset.uiKey);else expandedDetails.delete(n.dataset.uiKey)})}
function formControlFocused(){return !!document.activeElement?.matches('input,textarea,select')}
function flushDeferredRender(){if(renderDeferred&&!pointerDown&&!formControlFocused()){renderDeferred=false;render()}}
document.addEventListener('pointerdown',()=>{pointerDown=true},true);
for(const event of ['pointerup','pointercancel'])document.addEventListener(event,()=>{pointerDown=false;setTimeout(flushDeferredRender,0)},true);
document.addEventListener('focusout',()=>setTimeout(flushDeferredRender,0));
function render(){
 rememberDetails();
 const all=jobs(),counts=[['Active agents',all.filter(j=>['running','publishing'].includes(j.stage)).length],['Waiting',all.filter(j=>j.stage==='waiting').length],['Queued',all.filter(j=>['queued','review','checkpoint','publish'].includes(j.stage)).length],['Review passed',all.filter(j=>j.stage==='passed').length]];
 const stats=document.getElementById('stats');stats.replaceChildren();counts.forEach(([name,count])=>{const n=el('div','stat',name);n.append(el('b','',count));stats.append(n)});
 document.getElementById('health').textContent=['starting','waiting'].includes(login.status)?'GitHub login: scheduling held':state.paused?'Scheduling paused':'Controller connected';document.getElementById('pause').textContent=state.paused?'Resume scheduling':'Pause scheduling';
 const nav=document.getElementById('nav');nav.replaceChildren();['Tasks','Agents','Environments','Configuration','Events'].forEach(name=>nav.append(button(name,()=>{tab=name;render();if(name==='Configuration')loadConfig()},tab===name?'active':'')));
 if(tab==='Configuration'){if(!document.getElementById('configForm'))loadConfig();return}
 if(tab==='Environments'){renderEnvironments();return}
 const root=document.getElementById('content');root.replaceChildren();
 if(tab==='Tasks'){
  const input=el('input');input.id='search';input.placeholder='Search task title, ID, or status';input.value=search;input.oninput=()=>{search=input.value;renderTasks()};root.append(input,el('div'));root.lastChild.id='taskList';renderTasks();
 }else if(tab==='Agents'){
  const active=Object.values(state.jobs||{}).filter(j=>['running','publishing'].includes(j.stage));
  if(!active.length)root.append(el('div','notice','No agents are running. Waiting tasks and their blockers are shown in Tasks.'));
  active.forEach(j=>{const card=el('article','card');const live=activity[j.id]||{};card.append(el('h2','',j.role+' · '+j.title),stage(j),el('p','muted',elapsed(j.run_started_at)),el('p','muted',(live.event||'Awaiting session telemetry')+' · Last activity: '+date(live.last_activity)),el('p','mono','Task: '+j.id),el('p','mono','Session: '+(live.session||j.executor_session||j.reviewer_session||j.session||'Not recorded yet')),el('p','muted','Automatic refresh every 5 seconds. Timeline below shows starts, results, and blockers.'));card.append(button('View logs',()=>openAgentLogs(j.id,['publisher','checkpoint'].includes(j.role)?'executor':j.role)));root.append(card)});
    const history=el('details');history.dataset.uiKey='agent-history';history.open=expandedDetails.has(history.dataset.uiKey);history.append(el('summary','','Task agent logs (including completed tasks)'));
  Object.values(state.jobs||{}).forEach(j=>{const row=el('div','card');row.append(el('h3','',j.title));(j.id==='manager'?['manager']:['executor','reviewer']).forEach(role=>row.append(button(role+' logs',()=>openAgentLogs(j.id,role))));history.append(row)});root.append(history,el('div'));root.lastChild.id='agentLogs';
  if(selectedLog)loadAgentLogs();
  renderEvents(root,state.events.slice(-15));
 }else renderEvents(root,state.events);
}
function openAgentLogs(id,role){selectedLog={id:id,role:role};loadAgentLogs()}
async function loadAgentLogs(){try{const selected=selectedLog;if(!selected)return;const logs=await api('/api/agent-logs?id='+encodeURIComponent(selected.id)+'&role='+encodeURIComponent(selected.role));if(tab!=='Agents'||selected!==selectedLog)return;const root=document.getElementById('agentLogs');if(!root)return;root.replaceChildren();const card=el('article','card');card.append(el('h2','',selected.role+' logs · '+selected.id),el('p','muted',logs.notice),el('p','mono','Session: '+(logs.session||'not recorded')),button('Close logs',()=>{selectedLog=null;root.replaceChildren()}));(logs.entries||[]).forEach(entry=>{const block=el('div','event');block.append(el('small','',date(entry.at)+' · '+entry.kind),el('pre','detail mono',entry.text));card.append(block)});if(!logs.entries.length)card.append(el('p','muted','No displayable entries.'));root.append(card)}catch(e){toast(e.message)}}
function taskUpdatedTime(j){const time=Date.parse(j.updated_at||'');if(Number.isFinite(time)&&time>0)return time;let latest=0;for(const value of [j.run_started_at,j.added_at,...(state.events||[]).filter(e=>e.task===j.id&&!['cleanup','notification-error'].includes(e.kind)).map(e=>e.at)]){const parsed=Date.parse(value||'');if(Number.isFinite(parsed)&&parsed>latest)latest=parsed}return latest}
function compareTaskUpdated(a,b){return taskUpdatedTime(b)-taskUpdatedTime(a)||String(b.id).localeCompare(String(a.id))}
function renderTasks(){const root=document.getElementById('taskList');if(!root)return;rememberDetails(root);root.replaceChildren();const list=jobs().filter(j=>(j.title+' '+j.id+' '+j.stage).toLowerCase().includes(search.toLowerCase())).sort(compareTaskUpdated);
 list.forEach(j=>{const card=el('article','card'),row=el('div','row');row.append(el('h3','',j.title),stage(j));card.append(row,el('p','muted',j.role+' · '+j.id));
  const updated=taskUpdatedTime(j);if(updated)card.append(el('p','muted','Last updated: '+date(new Date(updated).toISOString())));
  const retryPending=Date.parse(j.retry_at)>Date.now();
  const expiredRetry=j.last_error==='Agent interrupted or exceeded its execution deadline; automatic retry scheduled'&&!retryPending;
  if(j.question)card.append(el('div','notice',j.question));else if(j.last_error&&!expiredRetry)card.append(el('div','notice',j.last_error));
  if(retryPending)card.append(el('p','muted','Next retry: '+date(j.retry_at)));
  else if(j.stage==='review'&&!state.paused&&Object.values(state.jobs||{}).some(other=>other.role==='reviewer'&&other.stage==='running'))card.append(el('p','muted','Waiting for the reviewer slot.'));
  const details=el('details');details.dataset.uiKey='task-review-'+j.id;details.open=expandedDetails.has(details.dataset.uiKey);details.append(el('summary','','Review and result details'),el('div','detail',(j.summary||'No result yet')+'\n\n'+(j.findings||[]).join('\n\n')),el('p','mono','Commit: '+(j.draft_sha?j.draft_sha+' (local, unpublished)':j.head||'not published')));card.append(details);
  card.append(el('p','muted','Automatic fixes: '+(j.fixes||0)+' · Fix limit: '+(j.fix_limit_disabled?'Disabled':'Enabled')));
  const actions=el('div','actions');if(j.pr_url&&j.pr_url.startsWith('https://github.com/')){const a=el('a','','Open PR');a.href=j.pr_url;a.target='_blank';a.rel='noopener noreferrer';actions.append(a)}
  if(['waiting','queued','review'].includes(j.stage)&&!j.closed_pr){actions.append(button('Retry',()=>command('retry',j.id)));if(j.stage==='waiting'){const answer=el('textarea');answer.id='answer-'+j.id;answer.value=drafts[j.id]||'';answer.oninput=()=>drafts[j.id]=answer.value;answer.placeholder='Answer the agent or confirm the missing resource is ready';card.append(answer);actions.append(button('Send answer',()=>command('answer',j.id,answer.value),'primary'))}}
  if(j.id!=='manager'&&!j.external&&!j.closed_pr&&!j.board_completed&&!['closed','completed'].includes(j.stage)){actions.append(button(j.fix_limit_disabled?'Enable fix limit':'Disable fix limit',()=>command(j.fix_limit_disabled?'enable-fix-limit':'disable-fix-limit',j.id)))};
  card.append(actions);root.append(card)
 });if(!list.length)root.append(el('div','notice','No matching tasks'))}
function renderEvents(root,events){root.append(el('h2','','Activity'));[...events].reverse().forEach(e=>{const n=el('div','event');n.append(el('small','',date(e.at)+' · '+e.kind+(e.task?' · '+e.task:'')),el('div','detail',e.message));root.append(n)});if(!events.length)root.append(el('p','muted','Events will appear as work progresses.'))}
function configFieldValue(field) {
 switch (field.dataset.kind) {
 case 'list':
  return field.value.split(/\r?\n/).map(path=>path.trim()).filter(Boolean);
 case 'number':
  return Number(field.value);
 case 'boolean':
  return field.value==='true';
 default:
  return field.value;
 }
}
async function loadConfig() {
 try {
  const cfg=await api('/api/config');
  if(tab!=='Configuration')return;
  const root=document.getElementById('content');
  root.replaceChildren();
  const form=el('form');
  form.id='configForm';
  const grid=el('div','grid');
  Object.entries(cfg).forEach(([key,value])=>{
   if(key==='blocked_reminders_enabled')return;
   const label=el('label','',key.replaceAll('_',' '));
   let field;
   if(Array.isArray(value)){
    field=el('textarea');
    field.value=value.join('\n');
    field.dataset.kind='list';
    label.append(field,el('small','muted','One workspace-relative path per line. Clear the list to remove the write grants.'));
   }else{
    if(typeof value==='boolean'){
     field=el('select');
     ['true','false'].forEach(v=>{
      const option=el('option','',v);
      option.value=v;
      field.append(option);
     });
    }else{
     field=el('input');
     field.type=typeof value==='number'?'number':'text';
    }
    field.value=String(value);
    field.dataset.kind=typeof value;
    label.append(field);
   }
   field.name=key;
   grid.append(label);
  });
  const reminderToggle=button('Telegram blocked reminders: '+(cfg.blocked_reminders_enabled===false?'Off':'On'),async()=>{
   await command('blocked-reminders','',String(cfg.blocked_reminders_enabled===false));
   await loadConfig();
  });
  reminderToggle.type='button';
  form.append(reminderToggle,el('p','muted','Controls repeated Task still blocked messages only. Initial questions and completion notifications stay enabled.'));
  const resetContext=button('Reset project orientation cache',async()=>{
   if(confirm('Clear the active environment’s project guide? The next executor will study the project again before development.'))await command('project-context-reset');
  });
  resetContext.type='button';
  resetContext.disabled=Object.values(state.jobs||{}).some(j=>['running','publishing'].includes(j.stage));
  form.append(resetContext,el('p','muted','The project structure and coding conventions are studied once and reused for this environment for up to 30 days. Reset after major architecture changes; current AGENTS.md always takes precedence.'));
  form.append(el('h2','','Runtime configuration'),el('p','muted','Changes are validated, saved, and applied when all workers are idle. Repository selection and GitHub sign-in are available in Environments. Integration credentials and isolation remain managed by setup files.'),grid,button('Save configuration',()=>{},'primary'));
  form.onsubmit=e=>{
   e.preventDefault();
   const patch={};
   form.querySelectorAll('input,select,textarea').forEach(field=>patch[field.name]=configFieldValue(field));
   command('config','','',patch);
  };
  root.append(form);
  if(state.pending_config)root.prepend(el('div','notice','Configuration change is pending until active workers finish.'));
 }catch(e){toast(e.message)}
}
function renderEnvironments(){if(query.get('edit')&&!editingEnvironment){const requested=environments.profiles.find(p=>p.id===query.get('edit'));query.delete('edit');if(requested){editingEnvironment=requested.id;environmentDraft={...requested}}}
 const root=document.getElementById('content');if(!document.getElementById('environmentForm')){
  root.replaceChildren();root.append(el('h2','','Working environments'),el('p','muted','One environment runs at a time. Tasks, branches, workspaces, logs, and model sessions stay separate. Switching requires idle agents. Environments can share the same Trello board and lists.'));
  const list=el('div');list.id='environmentList';const auth=el('article','card');auth.id='githubLogin';root.append(list,auth);
  const form=el('form','card');form.id='environmentForm';form.append(el('h2','',editingEnvironment?'Edit environment':'Add environment'));
  const grid=el('div','grid'),fields=[['name','Name'],['project_mode','Project source'],['repository','GitHub repository (owner/repo)'],['local_repository','Local Git repository directory'],['base_branch','Base branch'],['github_user','GitHub account'],['trello_board','Trello board ID'],['trello_todo','To Do list ID'],['trello_progress','In Progress list ID'],['trello_done','Done list ID']];
  fields.forEach(([key,title])=>{const label=el('label','',title);label.dataset.field=key;let input;if(key==='project_mode'){input=el('select');['github','local'].forEach(mode=>{const o=el('option','',mode==='github'?'Existing GitHub repository':'Local branches and local review');o.value=mode;input.append(o)})}else{input=el('input');input.type='text'}input.name=key;input.id='environment-'+key;input.value=environmentDraft[key]||(key==='project_mode'?'github':key==='base_branch'?'main':'');input.oninput=()=>{environmentDraft[key]=input.value;if(key==='project_mode')environmentMode()};if(key==='github_user')input.setAttribute('list','githubAccountNames');label.append(input);grid.append(label)});
  const names=el('datalist');names.id='githubAccountNames';form.append(grid,names,el('p','muted','Local projects import committed Git history into a private copy. Source files and uncommitted edits are not changed. Integration tokens and the isolated backend use this installation’s existing setup.'),button(editingEnvironment?'Save environment':'Create environment',()=>{},'primary'));const saveButton=form.lastChild;saveButton.type='submit';if(editingEnvironment){const advanced=el('div','grid');['worker_model','worker_effort','fallback_model','fallback_effort','manager_model','reviewer_model','reviewer_effort','other_effort','max_workers','max_fix_rounds','run_timeout_minutes','review_timeout_minutes','manager_interval_seconds','auto_continue_task_branches'].forEach(key=>{const label=el('label','',key.replaceAll('_',' ')),value=environmentDraft[key];let f;if(typeof value==='boolean'||key.endsWith('effort')){f=el('select');(typeof value==='boolean'?['true','false']:['low','medium','high','xhigh']).forEach(v=>{const o=el('option','',v);o.value=v;f.append(o)})}else{f=el('input');f.type=typeof value==='number'?'number':'text'}f.id='environment-'+key;f.name=key;f.dataset.runtime='true';f.dataset.kind=typeof value;f.value=String(value);f.required=true;f.oninput=()=>environmentDraft[key]=f.dataset.kind==='number'?Number(f.value):f.dataset.kind==='boolean'?f.value==='true':f.value;label.append(f);advanced.append(label)});form.append(el('h3','','Models and limits'),advanced,el('p','muted','Changing the project, account, branch, or Trello routing starts fresh in this environment. The previous setup stays available as a separate environment, retaining its tasks and sessions.'),button('Cancel edit',()=>{editingEnvironment=null;environmentDraft={};form.remove();renderEnvironments()}));form.lastChild.type='button';form.append(saveButton)}form.onsubmit=async e=>{e.preventDefault();const editID=editingEnvironment;const input={},patch={};form.querySelectorAll('input,select').forEach(f=>{if(f.dataset.runtime)patch[f.name]=f.dataset.kind==='number'?Number(f.value):f.dataset.kind==='boolean'?f.value==='true':f.value;else input[f.name]=f.value.trim()});const submit=saveButton;environmentSaving=true;form.querySelectorAll('button').forEach(b=>b.disabled=true);renderEnvironments();try{const result=await api('/api/command',{action:editID?'environment-update':'environment-create',id:editID||'',environment:input,patch:patch});toast(result.queued?'Request queued; check Events':editID?'Environment updated':'Environment created. Switch to it when ready.');environmentDraft={};editingEnvironment=null;form.remove();await refresh()}catch(err){toast(err.message)}finally{environmentSaving=false;form.querySelectorAll('button').forEach(b=>b.disabled=false)}};root.append(form);environmentMode();
 }
 const list=document.getElementById('environmentList');list.replaceChildren();const busy=Object.values(state.jobs||{}).some(j=>['running','publishing'].includes(j.stage))||['starting','waiting'].includes(login.status)||!!state.pending_config;
 environments.profiles.forEach(p=>{const card=el('article','card'),row=el('div','row');row.append(el('h3','',p.name),el('span','badge',p.id===environments.active?'Active':'Inactive'));card.append(row,el('p','mono',(p.project_mode==='local'?'Local Git repository':p.repository)+' · '+p.base_branch+(p.github_user?' · '+p.github_user:'')));const edit=button('Edit environment',()=>editEnvironment(p));edit.disabled=environmentSaving||(p.id===environments.active&&busy);card.append(edit);card.append(button(selectedEnvironment===p.id?'Hide settings':'View settings',()=>{selectedEnvironment=selectedEnvironment===p.id?null:p.id;renderEnvironments()}));if(selectedEnvironment===p.id){const detail=el('section','notice');detail.append(el('h3','','Saved environment settings'));const fields=[['Project source',p.project_mode],['Repository',p.project_mode==='local'?p.local_repository:p.repository],['Base branch',p.base_branch],['GitHub account',p.github_user||'Not used'],['Execution backend',p.backend],['Isolation',p.isolation_verified?'Verified':'Checked on first activation'],['Trello board',p.trello_board],['To Do list',p.trello_todo],['In Progress list',p.trello_progress],['Done list',p.trello_done],['Executor model',p.worker_model+' / '+p.worker_effort],['Fallback model',p.fallback_model+' / '+p.fallback_effort],['Manager model',p.manager_model+' / '+p.other_effort],['Reviewer model',p.reviewer_model+' / '+(p.reviewer_effort||p.other_effort)],['Maximum executors',p.max_workers],['Automatic fix limit',p.max_fix_rounds],['Run timeout (minutes)',p.run_timeout_minutes],['Review timeout (minutes)',p.review_timeout_minutes],['Board check interval (seconds)',p.manager_interval_seconds]];const grid=el('dl','grid');fields.forEach(([name,value])=>{const row=el('div');row.append(el('dt','muted',name),el('dd','mono',String(value??'Not set')));grid.append(row)});detail.append(grid);card.append(detail)}if(p.id!==environments.active){const b=button('Switch environment',async()=>{b.disabled=true;await command('environment-switch',p.id);},'primary');b.disabled=busy||environmentSaving;card.append(b)}const remove=button('Delete environment',async()=>{if(!confirm('Delete environment "'+p.name+'"? It will be removed from the list. Working files, task history, GitHub repositories, and account logins are retained.'))return;remove.disabled=true;try{const result=await api('/api/command',{action:'environment-delete',id:p.id});if(editingEnvironment===p.id){editingEnvironment=null;environmentDraft={};document.getElementById('environmentForm')?.remove()}if(selectedEnvironment===p.id)selectedEnvironment=null;toast(result.queued?'Deletion queued; check Events':'Environment deleted');await refresh()}catch(err){toast(err.message);remove.disabled=false}},'danger');remove.disabled=p.id===environments.active||environmentSaving;remove.title=p.id===environments.active?'Switch to another environment before deleting this one':'Remove this environment; keep working files and history';card.append(remove);list.append(card)});
 const auth=document.getElementById('githubLogin');auth.replaceChildren();auth.append(el('h2','','GitHub accounts'),el('p','muted',accounts.length?accounts.map(a=>a.login+' ('+a.state+')').join(', '):'No signed-in accounts found.'));
 if(login.status==='waiting'){const link=el('a','','Open GitHub device authorization');link.href='https://github.com/login/device';link.target='_blank';link.rel='noopener noreferrer';auth.append(el('p','','Enter this code on GitHub: '+login.code),link)}else if(login.status==='completed')auth.append(el('p','','Signed in as '+login.user));else if(login.error)auth.append(el('div','notice',login.error));else if(login.status==='starting')auth.append(el('p','','Requesting authorization code…'));
 if(['starting','waiting'].includes(login.status))auth.append(button('Cancel sign-in',()=>command('github-login-cancel')));else{const b=button('Sign in another GitHub account',()=>command('github-login'));b.disabled=busy;auth.append(b)}
 auth.append(el('p','muted','Choose the account for each environment explicitly. Sign-in runs on this machine; credentials stay with GitHub CLI and are never shared with agents.'));
 const names=document.getElementById('githubAccountNames');names.replaceChildren();accounts.forEach(a=>{const o=el('option');o.value=a.login;names.append(o)});
}
function editEnvironment(p){editingEnvironment=p.id;environmentDraft={...p};const form=document.getElementById('environmentForm');if(form)form.remove();renderEnvironments();document.getElementById('environmentForm').scrollIntoView({behavior:'smooth',block:'start'})}
function environmentMode(){const form=document.getElementById('environmentForm');if(!form)return;const local=form.elements.project_mode.value==='local';['repository','github_user','local_repository'].forEach(key=>{const shown=key==='local_repository'?local:!local;form.querySelector('[data-field="'+key+'"]').hidden=!shown;form.elements[key].required=shown});['name','base_branch','trello_board','trello_todo','trello_progress','trello_done'].forEach(key=>form.elements[key].required=true)}
async function refresh(){if(refreshing)return;refreshing=true;const focused=document.activeElement;const focusID=focused.id;const position=focused.selectionStart;try{state=await api('/api/status');const previous=environments.active;environments=await api('/api/environments');const previousLogin=login.status;login=await api('/api/github-login');if(previousLogin!==login.status)accountsChecked=0;if(previous&&previous!==environments.active){drafts={};selectedLog=null;search='';document.getElementById('content').replaceChildren()}const current=environments.profiles.find(p=>p.id===environments.active);document.getElementById('environmentLabel').textContent=current?current.name+' · '+(current.repository||'Local repository'):'Working environments';if(tab==='Environments'&&(Date.now()-accountsChecked>30000)){try{accounts=await api('/api/github-accounts')}catch(err){toast(err.message)}accountsChecked=Date.now()}if(tab==='Agents')activity=await api('/api/activity');if(formControlFocused()||pointerDown){renderDeferred=true;return}renderDeferred=false;render();const restored=document.getElementById(focusID);if(restored){restored.focus();if(position!==null&&position!==undefined&&restored.setSelectionRange)restored.setSelectionRange(position,position)}}catch(e){document.getElementById('health').textContent='Connection lost';toast('Controller unavailable: '+e.message)}finally{refreshing=false}}
document.getElementById('check').onclick=()=>command('check');document.getElementById('pause').onclick=()=>command(state.paused?'resume':'pause');refresh();setInterval(refresh,5000);
</script></body></html>`
