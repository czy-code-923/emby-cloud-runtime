"use client";
import {useState} from "react";
import type {LegacyPointsPlan,ShopSettings} from "@/lib/commerce-types";
import {useI18n} from "@/lib/i18n";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
export function LegacyPointsPlans({settings,busy,onSave}:{settings:ShopSettings;busy:boolean;onSave:(settings:ShopSettings)=>Promise<void>}){
 const {t}=useI18n(),[draft,setDraft]=useState<LegacyPointsPlan[]>();const plans=draft||settings.legacy_points_plans||[];
 function update(index:number,patch:Partial<LegacyPointsPlan>){setDraft(plans.map((p,i)=>i===index?{...p,...patch}:p))}
 return <section id="points-plans" className="space-y-4 rounded-2xl border bg-card p-5"><div><h2 className="font-medium">{t("v16.legacyPlans")}</h2><p className="mt-2 text-sm leading-relaxed text-muted-foreground">{t("v16.legacyHelp")}</p></div><div className="grid gap-3 md:grid-cols-3">{plans.map((p,i)=><fieldset key={p.id} disabled={busy} className="space-y-3 rounded-xl border p-4"><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={p.enabled} onChange={e=>update(i,{enabled:e.target.checked})}/>{t("v15.pointsListed")} · {p.id}</label><label className="block text-sm">{t("v16.planName")}<Input value={p.name} maxLength={40} onChange={e=>update(i,{name:e.target.value})}/></label><label className="block text-sm">{t("v9.cardDays")}<Input type="number" min={1} max={3650} value={p.days} onChange={e=>update(i,{days:Number(e.target.value)})}/></label><label className="block text-sm">{t("v15.pointsPrice")}<Input type="number" min={1} max={10000000} value={p.points} onChange={e=>update(i,{points:Number(e.target.value)})}/></label></fieldset>)}</div><div className="flex gap-3"><Button disabled={busy||!draft||plans.some(p=>!p.name.trim()||p.days<1||p.days>3650||p.points<1||p.points>10000000)} onClick={()=>void onSave({...settings,legacy_points_plans:plans}).then(()=>setDraft(undefined)).catch(()=>{})}>{t("common.save")}</Button><Button variant="outline" disabled={busy||!draft} onClick={()=>setDraft(undefined)}>{t("common.cancel")}</Button></div></section>
}
