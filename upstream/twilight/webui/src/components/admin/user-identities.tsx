"use client";
import {useCallback,useState} from "react";
import {api} from "@/lib/api";
import {useAsyncResource} from "@/hooks/use-async-resource";
import {useI18n} from "@/lib/i18n";
import {serviceTitle} from "@/lib/member-services";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
export function UserIdentities({uid}:{uid:number}){
 const {t}=useI18n(),[selected,setSelected]=useState("music"),[days,setDays]=useState(30),[busy,setBusy]=useState(false),[notice,setNotice]=useState("");
 const load=useCallback(async(signal?:AbortSignal)=>{const r=await api.userIdentities(uid,signal);if(!r.success||!r.data)throw new Error(r.message);return r.data},[uid]);const state=useAsyncResource(load,{throwOnError:false});
 async function save(value:number){if(!state.data||busy)return;setBusy(true);setNotice("");try{const r=await api.saveUserIdentity(uid,{service_id:selected,days:value,revision:state.data.revision});if(!r.success)throw new Error(r.message);setNotice(r.message);await state.execute()}catch(e){setNotice(e instanceof Error?e.message:t("ops.failed"))}finally{setBusy(false)}}
 return <section className="space-y-3 rounded-xl border p-3"><h3 className="text-sm font-medium">{t("v14.userIdentities")}</h3><div className="flex flex-wrap gap-2">{state.data?.identities.map(v=><span key={v.id} className="rounded-full bg-muted px-2 py-1 text-xs">{v.title}{v.active?"":" · "+t("v14.expired")}</span>)}</div>{state.data?.full_access?<p className="text-xs text-muted-foreground">{t("v14.fullAccessHint")}</p>:state.data&&<><div className="grid grid-cols-2 gap-2"><select aria-label={t("v14.identity")} className="min-w-0 rounded-lg border bg-background px-2 text-sm" value={selected} onChange={e=>setSelected(e.target.value)}>{state.data.services.map(v=><option value={v.id} key={v.id}>{serviceTitle(v)}{v.enabled?"":" · "+t("v14.disabled")}</option>)}</select><Input aria-label={t("v14.grantDays")} type="number" min={1} max={3650} value={days} onChange={e=>setDays(Number(e.target.value))}/></div>{state.data.grants[selected]>0&&<p className="text-xs text-muted-foreground">{t("mini.validUntil")} {new Date(state.data.grants[selected]*1000).toLocaleString()}</p>}<div className="flex flex-wrap gap-2"><Button type="button" size="sm" disabled={busy||days<1||days>3650||!state.data.services.find(v=>v.id===selected)?.enabled} onClick={()=>void save(days)}>{t("v14.grantOrExtend")}</Button><Button type="button" size="sm" variant="outline" disabled={busy||!state.data.grants[selected]} onClick={()=>void save(0)}>{t("v14.revokeIdentity")}</Button></div><p className="text-xs leading-relaxed text-muted-foreground">{t("v14.adjustHint")}</p></>}{(notice||state.error)&&<p role="status" className="text-xs">{notice||state.error}</p>}</section>
}
