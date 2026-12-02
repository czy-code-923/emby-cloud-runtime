"use client";
import {useCallback,useState} from "react";
import Link from "next/link";
import {api} from "@/lib/api";
import {useI18n} from "@/lib/i18n";
import {useAsyncResource} from "@/hooks/use-async-resource";
import {Input} from "@/components/ui/input";
import {Button} from "@/components/ui/button";
type Row={id:string;title:string;status:string;at:number;revision:string;deletable:boolean};
const destinations=[['users','/admin/users'],['codes','/admin/regcodes'],['announcements','/admin/announcements'],['requests','/admin/requests'],['audit','/admin/audit-logs'],['violations','/admin/violations'],['email','/admin/email'],['bangumi','/admin/bangumi'],['backups','/admin/database'],['certificates','/admin/entries'],['tickets','/admin/tickets'],['identity','/admin/member-services']] as const;
export default function RecordsPage(){
 const {t}=useI18n();const [kind,setKind]=useState('scheduler'),[query,setQuery]=useState(''),[selected,setSelected]=useState<Row|null>(null),[password,setPassword]=useState(''),[busy,setBusy]=useState(false),[notice,setNotice]=useState('');
 const load=useCallback(async(signal?:AbortSignal)=>{const r=await api.adminRecords<{items:Row[]}>(kind,signal);if(!r.success||!r.data)throw Error(r.message);return {...r.data,kind}},[kind]);const state=useAsyncResource(load,{throwOnError:false});const rows=state.data?.kind===kind?state.data.items:[];
 async function remove(){if(!selected)return;setBusy(true);try{const r=await api.deleteAdminRecord(kind,selected.id,selected.revision,password);if(!r.success)throw Error(r.message);setSelected(null);setNotice(r.message);await state.execute()}catch(e){setNotice(e instanceof Error?e.message:String(e))}finally{setPassword('');setBusy(false)}}
 return <div className="space-y-5"><header><h1 className="text-2xl font-medium">{t('v19.recordsTitle')}</h1><p className="mt-2 text-sm text-muted-foreground">{t('v19.recordsHelp')}</p></header>
 <div className="flex flex-wrap gap-2">{destinations.map(([key,url])=><Link key={key} href={url} className="rounded-lg border px-3 py-2 text-sm">{t(`v19.recordLinks.${key}`)} ↗</Link>)}</div>
 <div className="flex flex-wrap gap-3"><select disabled={busy} aria-label={t('v19.recordCategory')} className="rounded-xl border bg-background p-2" value={kind} onChange={e=>{setKind(e.target.value);setSelected(null);setPassword('')}}>{['scheduler','drafts','runtime','orders'].map(k=><option key={k} value={k}>{t(`v19.recordKinds.${k}` as any)}</option>)}</select><Input aria-label={t('v19.recordSearch')} placeholder={t('v19.recordSearch')} value={query} onChange={e=>setQuery(e.target.value)} className="max-w-md"/><Button variant="outline" onClick={()=>void state.execute()}>{t('common.refresh')}</Button></div>
 {(notice||state.error)&&<p role="status" className="text-sm">{notice||String(state.error)}</p>}
 <div className="space-y-2">{rows.filter(r=>`${r.id} ${r.title} ${r.status}`.toLowerCase().includes(query.toLowerCase())).map(r=><article key={r.id} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border p-3"><div className="min-w-0"><p className="break-all text-sm font-medium">{r.title||r.id}</p><p className="break-all text-xs text-muted-foreground">{r.id} · {r.status} · {r.at?new Date(r.at*1000).toLocaleString():''}</p></div><Button variant="outline" disabled={!r.deletable||busy} title={r.deletable?'':t('v19.protectedRecord')} onClick={()=>{setSelected(r);setPassword('')}}>{kind==='orders'?t('v19.archive'):t('common.delete')}</Button></article>)}</div>
 {!rows.length&&!state.isLoading&&<p className="text-sm text-muted-foreground">{t('v19.noMatches')}</p>}
 {selected&&<section className="space-y-3 rounded-xl border border-destructive/40 p-4"><p className="font-medium">{kind==='orders'?t('v19.archive'):t('common.delete')} · {selected.title}</p><p className="text-sm text-muted-foreground">{kind==='orders'?t('v19.archiveHelp'):t('v19.deleteHelp')}</p><label className="block text-sm">{t('ops.password')}<Input type="password" autoComplete="current-password" value={password} onChange={e=>setPassword(e.target.value)}/></label><div className="flex gap-2"><Button variant="destructive" disabled={busy||!password} onClick={()=>void remove()}>{t('common.confirm')}</Button><Button variant="outline" disabled={busy} onClick={()=>{setSelected(null);setPassword('')}}>{t('common.cancel')}</Button></div></section>}
 <Link href="/admin/finance" className="block text-sm text-primary">{t('v19.financeBoundary')} ↗</Link></div>
}
