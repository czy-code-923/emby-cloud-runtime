"use client";
import {useCallback,useMemo,useState} from "react";
import Link from "next/link";
import {Search} from "lucide-react";
import {api} from "@/lib/api";
import {useAsyncResource} from "@/hooks/use-async-resource";
import {useI18n} from "@/lib/i18n";
import {Input} from "@/components/ui/input";
type Entry={id:string;label:string;description:string;section:string;url:string};
type Data={items:Entry[];registration:{limit:number;registered:number;reserved:number;remaining:number|null;unlimited:boolean}};
export function AdminSettingsSearch(){
 const {t}=useI18n();const [query,setQuery]=useState("");
 const load=useCallback(async(signal?:AbortSignal)=>{const r=await api.adminSettingsIndex<Data>(signal);if(!r.success||!r.data)throw Error(r.message);return r.data},[]);
 const state=useAsyncResource(load,{throwOnError:false});
 const matches=useMemo(()=>{const words=query.trim().toLowerCase().split(/\s+/).filter(Boolean);return words.length?(state.data?.items??[]).filter(e=>words.every(w=>`${e.id} ${e.label} ${e.description} ${e.section}`.toLowerCase().includes(w))).slice(0,30):[]},[query,state.data]);
 const capacity=state.data?.registration;
 return <section className="space-y-3 rounded-2xl border bg-card p-4"><div className="flex flex-wrap items-center justify-between gap-2"><h2 className="font-medium">{t("v19.searchTitle")}</h2><Link href="/admin/records" className="text-sm text-primary">{t("v19.recordsTitle")} ↗</Link></div>
 <div className="relative"><Search className="absolute left-3 top-3 h-4 w-4 text-muted-foreground"/><Input value={query} onChange={e=>setQuery(e.target.value)} placeholder={t("v19.searchHint")} aria-label={t("v19.searchTitle")} className="pl-10"/></div>
 {state.error&&<p role="alert" className="text-sm text-destructive">{String(state.error)}</p>}
 {query.trim()&&<div aria-live="polite" className="max-h-[45dvh] space-y-2 overflow-y-auto">{matches.map(e=><Link key={e.id} href={e.url} prefetch={false} className="block rounded-xl border p-3 text-sm hover:bg-accent"><span className="font-medium">{e.label}</span><small className="ml-2 text-muted-foreground">{e.section} · {e.id}</small><p className="mt-1 text-xs text-muted-foreground">{e.description}</p></Link>)}{!matches.length&&<p className="text-sm text-muted-foreground">{t("v19.noMatches")}</p>}</div>}
 {capacity&&<div className="flex flex-wrap gap-x-5 gap-y-2 rounded-xl bg-muted/40 px-3 py-2 text-sm"><span>{t("v19.capacity")} <b>{capacity.unlimited?t("v19.unlimited"):capacity.limit}</b></span><span>{t("v19.registered")} {capacity.registered}</span><span>{t("v19.reserved")} {capacity.reserved}</span><span>{t("v19.remaining")} {capacity.remaining??t("v19.unlimited")}</span><Link href="/admin/config?find=emby_user_limit#section-Emby" className="text-primary">{t("v19.configure")} ↗</Link></div>}
 </section>
}
