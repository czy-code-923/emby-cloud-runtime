"use client";
import Image from "next/image";
import {useCallback,useState} from "react";
import {api} from "@/lib/api";
import {useI18n} from "@/lib/i18n";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {useAsyncResource} from "@/hooks/use-async-resource";
import {sanitizeImageUrl} from "@/lib/safe-url";
import type {Promotion,PromotionSettings} from "@/lib/promotion-types";
export function PromotionHelp(){
 const {t}=useI18n();const [busy,setBusy]=useState(false),[notice,setNotice]=useState(""),[draft,setDraft]=useState<PromotionSettings>();
 const load=useCallback(async(signal?:AbortSignal)=>{const r=await api.promotions<PromotionSettings>(signal);if(!r.success||!r.data)throw new Error(r.message);return r.data},[]);
 const state=useAsyncResource(load,{throwOnError:false}),v=draft||state.data;
 const update=(patch:Partial<PromotionSettings>)=>{if(v)setDraft({...v,...patch})};
 const item=(index:number,patch:Partial<Promotion>)=>{setDraft(previous=>{const base=previous||state.data;return base?{...base,items:base.items.map((p,i)=>i===index?{...p,...patch}:p)}:base})};
 const previewImage=(raw:string)=>{try{const path=new URL(raw).pathname;return /^\/api\/v2\/commerce\/assets\/[a-f0-9]{16}\.(png|jpg)$/.test(path)?path:undefined}catch{return undefined}};
 async function run(fn:()=>Promise<void>){if(busy)return;setBusy(true);setNotice("");try{await fn()}catch(e){setNotice(e instanceof Error?e.message:String(e))}finally{setBusy(false)}}
 return <section className="space-y-4 rounded-2xl border bg-card p-5" id="promotions"><h2 className="font-medium">{t("v20.promotionTitle")}</h2><p className="max-w-3xl text-sm leading-6 text-muted-foreground">{t("v20.promotionHelp")}</p>
 {(notice||state.error)&&<p role="status" className="rounded-xl bg-muted p-3 text-sm">{notice||state.error}</p>}
 {v&&<><div className="flex flex-wrap gap-x-8 gap-y-4"><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={v.enabled} onChange={e=>update({enabled:e.target.checked})}/>{t("v20.enabled")}</label><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={v.show_link} onChange={e=>update({show_link:e.target.checked})}/>{t("v20.showLink")}</label></div>
 <div className="grid gap-4 sm:grid-cols-2"><label className="space-y-2 text-sm">{t("v20.miniInterval")}<Input type="number" min={5} max={60} value={v.interval_seconds} onChange={e=>update({interval_seconds:Number(e.target.value)})}/></label><label className="space-y-2 text-sm">{t("v20.botInterval")}<Input type="number" min={30} max={3600} value={v.bot_interval_seconds} onChange={e=>update({bot_interval_seconds:Number(e.target.value)})}/></label></div>
 <div className="grid gap-4 lg:grid-cols-2">{v.items.map((p,i)=><article key={p.id} className="min-w-0 space-y-3 rounded-2xl border bg-muted/10 p-4"><div className="flex flex-wrap items-center justify-between gap-2"><h3 className="text-sm font-medium">{t("v20.card")} {i+1}</h3><div className="flex items-center gap-3 text-sm"><label className="flex items-center gap-2"><input type="checkbox" checked={p.enabled} onChange={e=>item(i,{enabled:e.target.checked})}/>{t("v20.enabled")}</label><Button size="sm" variant="ghost" disabled={busy} onClick={()=>update({items:v.items.filter(x=>x.id!==p.id)})}>{t("common.delete")}</Button></div></div>
 <label className="block space-y-2 text-sm">{t("v20.text")}<textarea className="min-h-20 w-full rounded-xl border bg-background p-3" maxLength={400} value={p.text} onChange={e=>item(i,{text:e.target.value})}/></label>
 <label className="block space-y-2 text-sm">{t("v20.image")}<Input type="url" value={p.image} placeholder="https://…/banner.jpg" onChange={e=>item(i,{image:e.target.value})}/><input type="file" accept="image/png,image/jpeg" disabled={busy} className="block max-w-full text-xs" onChange={e=>{const file=e.target.files?.[0];if(file)void run(async()=>{const r=await api.uploadPromotionImage(file);if(!r.success||!r.data)throw new Error(r.message);item(i,{image:r.data.url})});e.target.value=""}}/></label>
 {previewImage(p.image)&&<div className="overflow-hidden rounded-xl bg-slate-100"><Image src={sanitizeImageUrl(previewImage(p.image))||"/brand/jianwei-panel.png"} alt={t("v20.preview")} width={1200} height={400} unoptimized className="aspect-[3/1] w-full object-contain" onError={()=>setNotice(t("v20.invalidImage"))}/></div>}
 <label className="block space-y-2 text-sm">{t("v20.url")}<Input type="url" value={p.url} placeholder="https://…" onChange={e=>item(i,{url:e.target.value})}/></label><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={p.show_link} onChange={e=>item(i,{show_link:e.target.checked})}/>{t("v20.showLink")}</label>
 </article>)}</div>
 <p className="text-xs leading-6 text-muted-foreground">{t("v20.imageHelp")}</p><div className="flex flex-wrap gap-3"><Button variant="outline" disabled={busy||v.items.length>=8} onClick={()=>update({items:[...v.items,{id:crypto.randomUUID(),text:"",image:"",url:"",enabled:true,show_link:true}]})}>{t("v20.add")}</Button><Button disabled={busy} onClick={()=>void run(async()=>{const r=await api.savePromotions(v);if(!r.success)throw new Error(r.message);setNotice(r.message);setDraft(undefined);await state.execute()})}>{t("common.save")}</Button><Button variant="outline" disabled={busy} onClick={()=>void run(async()=>{const r=await api.promotionExample();if(!r.success)throw new Error(r.message);setNotice(r.message)})}>{t("v19.promotionExample")}</Button></div></>}
 <p className="text-xs leading-6 text-muted-foreground">{t("v19.promotionHelp")}</p>
 </section>
}
