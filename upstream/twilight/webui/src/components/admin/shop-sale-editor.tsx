"use client";
import type {ShopProduct,ShopSale} from "@/lib/commerce-types";
import {useI18n} from "@/lib/i18n";
import {MoneyInput} from "@/components/money-input";
import {Input} from "@/components/ui/input";
const empty:ShopSale={enabled:false,label:"",price_cents:0,starts_at:0,ends_at:0};
function local(value:number){if(!value)return "";const d=new Date(value*1000);return new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,16)}
export function ShopSaleEditor({product,onChange}:{product:ShopProduct;onChange:(sale:ShopSale)=>void}){
 const {t}=useI18n();const sale=product.sale||empty;
 const update=(patch:Partial<ShopSale>)=>onChange({...sale,...patch});
 return <fieldset className="space-y-3 rounded-xl border border-amber-200/70 bg-amber-50/40 p-4 sm:col-span-3 dark:border-amber-900 dark:bg-amber-950/10"><legend className="px-2 text-sm font-medium">{t("sale.title")}</legend>
 <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={sale.enabled} onChange={e=>update({enabled:e.target.checked})}/>{t("sale.enable")}</label>
 {sale.enabled&&<div className="grid gap-3 sm:grid-cols-2"><label className="text-sm">{t("sale.label")}<Input maxLength={40} value={sale.label} onChange={e=>update({label:e.target.value})}/></label><label className="text-sm">{t("sale.price")}<MoneyInput value={sale.price_cents} minimum={1} onChange={price_cents=>update({price_cents})}/></label>
 <label className="text-sm">{t("sale.starts")}<Input required type="datetime-local" value={local(sale.starts_at)} onChange={e=>update({starts_at:e.target.value?Math.floor(new Date(e.target.value).getTime()/1000):0})}/></label><label className="text-sm">{t("sale.ends")}<Input required type="datetime-local" value={local(sale.ends_at)} onChange={e=>update({ends_at:e.target.value?Math.floor(new Date(e.target.value).getTime()/1000):0})}/></label>
 <p className="text-xs leading-relaxed text-muted-foreground sm:col-span-2">{t("sale.help")}</p></div>}
 </fieldset>
}
