"use client";
import {useState} from "react";
import type {ShopProduct} from "@/lib/commerce-types";
import {serviceTitle,type MemberService} from "@/lib/member-services";
import {useI18n} from "@/lib/i18n";
import {Button} from "@/components/ui/button";
export function ServiceProductDrafts({services,products,onChange}:{services:MemberService[];products:ShopProduct[];onChange:(products:ShopProduct[])=>void}){
 const {t}=useI18n(),[id,setID]=useState(""),[days,setDays]=useState(30);const available=services.filter(s=>s.enabled),selected=available.find(v=>v.id===id)||available[0];
 function add(){if(!selected)return;const source=products.find(p=>p.service_id===selected.id);const next=[...products];for(const kind of [1,2]){if(kind===1&&!selected.register_enabled||kind===2&&!selected.renew_enabled||next.some(p=>p.service_id===selected.id&&p.kind===kind&&p.days===days))continue;next.push({id:crypto.randomUUID(),service_id:selected.id,name:`${serviceTitle(selected)} · ${t(kind===1?"commerce.registration":"commerce.renewal")} · ${days}${t("mini.days")}`,kind,days,price_cents:source?.price_cents||0,points_price:source?.points_price||selected.points||0,enabled:false,points_enabled:false,stock:-1})}onChange(next)}
 return <section className="space-y-3 rounded-xl border border-primary/20 bg-primary/5 p-4"><h3 className="text-sm font-medium">{t("v16.scopedProducts")}</h3><p className="text-xs leading-relaxed text-muted-foreground">{t("v16.scopedHelp")}</p><div className="flex flex-wrap gap-3"><select aria-label={t("v14.identity")} className="min-w-0 rounded-lg border bg-background p-2 text-sm" value={selected?.id||""} onChange={e=>setID(e.target.value)}>{available.map(v=><option key={v.id} value={v.id}>{serviceTitle(v)}</option>)}</select><select aria-label={t("v9.cardDays")} className="rounded-lg border bg-background p-2 text-sm" value={days} onChange={e=>setDays(Number(e.target.value))}>{[30,90,365].map(n=><option value={n} key={n}>{n} {t("mini.days")}</option>)}</select><Button type="button" variant="outline" disabled={!selected||products.length>125} onClick={add}>{t("v16.addScopedDrafts")}</Button></div></section>
}
