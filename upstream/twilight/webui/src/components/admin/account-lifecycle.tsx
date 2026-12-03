"use client";
import {useState} from "react";
import {api} from "@/lib/api";
import {useI18n} from "@/lib/i18n";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Dialog,DialogContent,DialogHeader,DialogTitle,DialogDescription} from "@/components/ui/dialog";
type Ban={uid:number;username:string;telegram_id?:number;created_at:number};
export function AccountLifecycle(){
 const {t}=useI18n(),[open,setOpen]=useState(false),[rows,setRows]=useState<Ban[]>([]),[target,setTarget]=useState<Ban|null>(null),[password,setPassword]=useState(""),[notice,setNotice]=useState(""),[busy,setBusy]=useState(false);
 async function load(){setBusy(true);setNotice("");try{const r=await api.accountBans<Ban[]>();if(!r.success)throw Error(r.message);setRows(r.data||[]);setOpen(true)}catch(e){setNotice(e instanceof Error?e.message:String(e))}finally{setBusy(false)}}
 async function remove(){if(!target||busy)return;setBusy(true);setNotice("");try{const r=await api.removeAccountBan(target.uid,password);if(!r.success)throw Error(r.message);setRows(rows.filter(x=>x.uid!==target.uid));setTarget(null);setPassword("")}catch(e){setNotice(e instanceof Error?e.message:String(e))}finally{setBusy(false)}}
 return <><Button variant="outline" disabled={busy} onClick={()=>void load()}>{t("accountLifecycle.title")}</Button><Dialog open={open} onOpenChange={v=>{setOpen(v);setTarget(null);setPassword("")}}><DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-xl"><DialogHeader><DialogTitle>{t("accountLifecycle.title")}</DialogTitle><DialogDescription>{t("accountLifecycle.policy")}</DialogDescription></DialogHeader><p className="text-sm text-muted-foreground">{t("accountLifecycle.hint")}</p>{!rows.length&&<p>{t("accountLifecycle.empty")}</p>}{rows.map(x=><div key={x.uid} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border p-3"><div><strong>{x.username}</strong><p className="text-xs text-muted-foreground">UID {x.uid}{x.telegram_id?` · TG ${x.telegram_id}`:""}</p></div><Button size="sm" variant="outline" onClick={()=>{setTarget(x);setPassword("");setNotice("")}}>{t("accountLifecycle.remove")}</Button></div>)}{target&&<div className="space-y-3 rounded-xl border p-4"><strong>{target.username}</strong><Input type="password" autoComplete="current-password" value={password} placeholder={t("accountLifecycle.password")} onChange={e=>setPassword(e.target.value)}/><Button disabled={busy||!password} onClick={()=>void remove()}>{t("accountLifecycle.confirm")}</Button></div>}{notice&&<p role="status" className="text-sm text-destructive">{notice}</p>}</DialogContent></Dialog>{!open&&notice&&<span role="status">{notice}</span>}</>;
}
