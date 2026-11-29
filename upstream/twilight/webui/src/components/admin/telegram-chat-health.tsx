"use client";
import {useCallback,useEffect,useState} from "react";
import Link from "next/link";
import {api} from "@/lib/api";
import {useI18n,type MessageKey} from "@/lib/i18n";
import {useAsyncResource} from "@/hooks/use-async-resource";
import {Button} from "@/components/ui/button";
import {Card,CardContent} from "@/components/ui/card";
type ChatHealth={id:string;kind:string;title?:string;status:string;reason?:string;bot_status?:string};
export function TelegramChatHealth(){
 const {t}=useI18n(),[pending,setPending]=useState(false),[notice,setNotice]=useState("");
 const load=useCallback(async(signal?:AbortSignal)=>{const r=await api.getSchedulerJobLastRun("telegram_chat_health",signal);if(!r.success||!r.data)throw new Error(r.message);return r.data.last_run},[]);
 const state=useAsyncResource(load,{throwOnError:false}),refresh=state.execute;
 useEffect(()=>{if(!pending)return;const end=Date.now()+120000;let checking=false;const timer=setInterval(()=>{if(checking)return;checking=true;void refresh().then(run=>{if(!run||Date.now()>end||!['queued','running','cancel_requested'].includes(run.status))setPending(false)}).catch(()=>setPending(false)).finally(()=>{checking=false})},2000);return()=>clearInterval(timer)},[pending,refresh]);
 async function check(){if(pending)return;setPending(true);setNotice("");try{const r=await api.triggerSchedulerJob("telegram_chat_health");if(!r.success)throw new Error(r.message);await refresh()}catch(e){setNotice(e instanceof Error?e.message:t("ops.failed"));setPending(false)}}
 const summary=state.data?.summary,items=(Array.isArray(summary?.items)?summary.items:[]) as ChatHealth[];
 const statusLabel=(v:string)=>t(("schedulerCheck."+(['ok','unavailable','permission_missing','type_mismatch'].includes(v)?v:'unavailable')) as MessageKey);
 return <Card><CardContent className="space-y-4 p-5"><div className="flex flex-wrap items-center justify-between gap-3"><h2 className="text-lg font-medium">{t("schedulerCheck.title")}</h2><div className="flex gap-2"><Button variant="outline" disabled={pending} onClick={()=>void check()}>{t("schedulerCheck.check")}</Button><Button variant="ghost" onClick={()=>void refresh()}>{t("common.refresh")}</Button></div></div><p className="text-sm leading-relaxed text-muted-foreground">{t("schedulerCheck.hint")}</p>{(notice||state.error)&&<p role="alert" className="text-sm text-destructive">{notice||state.error}</p>}{pending&&<p role="status" className="text-sm">{t("schedulerCheck.waiting")}</p>}{!state.data&&!pending&&<p className="text-sm text-muted-foreground">{t("schedulerCheck.never")}</p>}{!!summary?.checked_at&&<p className="text-xs text-muted-foreground">{new Date(Number(summary.checked_at)*1000).toLocaleString()}</p>}{items.map(v=><div className="rounded-xl border p-3" key={v.kind+v.id}><div className="flex flex-wrap items-center justify-between gap-2"><span className="text-sm font-medium">{t(v.kind==='channel'?'schedulerCheck.channel':'schedulerCheck.group')} · {v.title||v.id}</span><span className={`rounded-full px-2 py-1 text-xs ${v.status==='ok'?'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300':'bg-amber-500/10 text-amber-700 dark:text-amber-300'}`}>{statusLabel(v.status)}</span></div><p className="mt-1 break-all text-xs text-muted-foreground">{v.id}{v.bot_status?` · ${v.bot_status}`:""}</p>{v.reason&&<p className="mt-2 text-sm leading-relaxed">{v.reason}</p>}</div>)}{summary?.skipped===true&&<p className="text-sm text-muted-foreground">{String(summary.reason||"")}</p>}<Link className="inline-block text-sm text-primary" href="/admin/scheduler">{t("schedulerCheck.viewHistory")}</Link></CardContent></Card>
}
