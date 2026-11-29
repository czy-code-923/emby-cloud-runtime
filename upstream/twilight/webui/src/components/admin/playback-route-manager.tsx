"use client";
import {useCallback,useEffect,useState} from "react";
import {api} from "@/lib/api";
import type {PlaybackRouteRule} from "@/lib/api-types";
import {useAsyncResource} from "@/hooks/use-async-resource";
import {useI18n} from "@/lib/i18n";
import {useToast} from "@/hooks/use-toast";
import {Button} from "@/components/ui/button";
import {Card,CardContent} from "@/components/ui/card";

export function PlaybackRouteManager(){
 const {t}=useI18n(),{toast}=useToast();const [items,setItems]=useState<PlaybackRouteRule[]>([]),[busy,setBusy]=useState(false);
 const load=useCallback(async(signal?:AbortSignal)=>{const res=await api.playbackRoutes(signal);if(!res.success||!res.data)throw new Error(res.message);return res.data},[]);
 const {data,error,isLoading,execute}=useAsyncResource(load,{immediate:true,throwOnError:false});
 useEffect(()=>{if(data)setItems(data.items)},[data]);
 const update=(host:string,patch:Partial<PlaybackRouteRule>)=>setItems(old=>{const rule=old.find(v=>v.host===host)||{host,restricted:false,library_ids:[]};return [...old.filter(v=>v.host!==host),{...rule,...patch}]});
 const save=async()=>{if(!data)return;setBusy(true);try{const res=await api.savePlaybackRoutes(data.revision,items.filter(v=>data.entries.some(e=>e.host===v.host)));if(!res.success)throw new Error(res.message);await execute();toast({title:t("v13.routesSaved"),variant:"success"})}catch(e){toast({title:t("common.operationFailed"),description:e instanceof Error?e.message:undefined,variant:"destructive"})}finally{setBusy(false)}};
 return <Card id="playback-libraries"><CardContent className="space-y-5 p-5">
  <div className="flex flex-wrap items-start justify-between gap-3"><div><h2 className="text-xl font-semibold">{t("v13.routesTitle")}</h2><p className="mt-1 max-w-3xl text-sm text-muted-foreground">{t("v13.routesHelp")}</p></div><Button variant="outline" disabled={busy||isLoading} onClick={()=>void execute()}>{t("v13.detectLibraries")}</Button></div>
  {(error||data&&!data.libraries_available)&&<p role="alert" className="rounded-xl bg-destructive/10 p-3 text-sm text-destructive">{error||t("v13.librariesUnavailable")}</p>}
  <div className="grid gap-4 xl:grid-cols-2">{data?.entries.map(entry=>{const rule=items.find(v=>v.host===entry.host);return <fieldset key={entry.host} disabled={busy} className="min-w-0 space-y-4 rounded-2xl border bg-muted/10 p-4"><legend className="max-w-full px-1 text-base font-medium">{entry.name||entry.host}</legend><p className="break-all text-sm text-muted-foreground">{entry.url}</p><div className="flex flex-wrap gap-2 text-xs"><span className="rounded-full border px-2 py-1">{entry.kind==="ordinary"?t("v13.ordinary"):entry.kind==="whitelist"?t("v13.whitelist"):t("v13.partition")}</span>{!entry.enabled&&<span className="rounded-full border px-2 py-1">{t("v13.draft")}</span>}{entry.profile&&<a href="#certificates" className="rounded-full border px-2 py-1 text-primary underline-offset-2 hover:underline">{t("v13.certificateEntry")}</a>}</div>
   <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={rule?.restricted||false} onChange={e=>update(entry.host,{restricted:e.target.checked,library_ids:e.target.checked?rule?.library_ids||[]:[]})}/>{t("v13.explicitLibraries")}</label>
   {rule?.restricted?<div className="space-y-3"><div className="grid gap-2 sm:grid-cols-2">{data.libraries.map(lib=><label key={lib.id} className="flex min-w-0 items-start gap-2 rounded-xl border bg-background p-3 text-sm"><input type="checkbox" className="mt-1 shrink-0" checked={rule.library_ids.includes(lib.id)} onChange={e=>update(entry.host,{library_ids:e.target.checked?[...rule.library_ids,lib.id]:rule.library_ids.filter(v=>v!==lib.id)})}/><span className="min-w-0 break-words">{lib.name}<small className="mt-1 block text-muted-foreground">{lib.type||t("v13.library")}</small></span></label>)}</div>{!rule.library_ids.length&&<p className="text-sm text-amber-600 dark:text-amber-400">{t("v13.emptyScope")}</p>}</div>:<p className="text-sm text-muted-foreground">{t("v13.inheritScope")}</p>}
  </fieldset>})}</div>
  {data&&!data.entries.length&&<p className="text-sm text-muted-foreground">{t("v13.noLines")}</p>}
  <p className="text-xs leading-relaxed text-muted-foreground">{t("v13.routeBoundary")}</p><Button disabled={busy||!data||!data.libraries_available} onClick={()=>void save()}>{t("v13.saveRoutes")}</Button>
 </CardContent></Card>;
}
