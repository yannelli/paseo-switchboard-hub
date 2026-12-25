const self = {id:'b', kind:'browser', name:'phone', key:'key', projects:{studio:'full', atlas:'read'}}
const host = {id:'h', name:'orchard', online:true, seen:Date.now(), kind:'host', projects:{studio:'full',atlas:'full'},
  key:'a', platform:'macOS', tags:['design'], description:'Studio workstation', endpoints:[
    {address:'draft', title:'Drafting agent', project:'studio', capabilities:['ask','delegate']},
    {address:'review', title:'Review bot', project:'studio', capabilities:['message']}]}
const remote = {...host,id:'w',name:'west', online:false,seen:Date.now()-3600000, platform:'Linux'}
const state = {self,peers:[host,remote],vapid:'test',passkey:false}
const events = []
function add(kind, title, text, options = {}, body = {}) {
  const seq = events.length + 1
  events.push({id:String(seq),from:'h',to:'b',source:'owner',target:'owner',kind,thread:String(seq),seq,
    created:Date.now() + (seq-8)*180000, expires:Date.now()+86400000, project:'studio',...options,body:{title,text,...body}})
  return events.at(-1)
}
const item = {actions:true,revision:1,itemId:'review',status:'decision'}
add('decision','Old review','',{thread:'review'},item)
add('ask','Review the launch plan','Requesting approval.',{from:'w',project:'atlas'})
add('dispatch','Tune the import pipeline','Measure the new batch size.',{}, {itemId:'import',revision:2,status:'doing'})
add('message','Notes from the workshop','<img src=x onerror=alert(1)>',{source:'draft'})
add('decision','Choose a release window','Morning or evening?',{from:'w',thread:'release'},{...item,itemId:'window'})
add('dispatch','Reconcile project estimates','Review this week.',{project:'atlas'},{itemId:'estimate',revision:1,status:'todo'})
add('message','Copy edits are ready','Ready for another pass.',{source:'review'})
add('decision','Approve the new type scale','The smaller labels fit on a phone now. Keep the compact scale or use the original size across all screens?',
  {thread:'review'},{...item,revision:3,owner:'Morgan',history:['Opened a design review'],url:'javascript:alert(1)'})
add('decision','Stale review','',{thread:'review'},{...item,revision:2})
let watch = () => {}
const mock = window.mock = {events,state,add,ack:[],sent:[],requests:[],refresh:()=>watch(),status:0}
export async function pair(url,code,name,kind) {
  if (code !== '12345678') throw new Error('Bad code')
  mock.status = 409
  return {url,code:undefined,name,kind,id:'b',key:'key'}
}
export async function fingerprint() { return '1234ABCD1234ABCD1234' }
export function connect() {
  return {
    async state() {
      if (!navigator.onLine) throw new Error('offline')
      if (mock.status) throw Object.assign(new Error('sync'),{status:mock.status})
      return structuredClone(state)
    },
    async inbox(after) {mock.requests.push(after);return events.filter(e=>e.seq>after).slice(0,100)},
    async ack(ids) {mock.ack.push(...ids)},
    async send(message) {
      mock.sent.push(message)
      return add(message.kind,'','',{...message,from:'b'},message.body)
    },
    watch(fn) {watch=fn;return ()=>{watch=()=>{}}},
    async enroll() {state.passkey=true}, async unlock() {state.passkey=true;mock.unlocked=true},
    async notifications(sub,prefs) {mock.notifications={sub,prefs}},
  }
}
