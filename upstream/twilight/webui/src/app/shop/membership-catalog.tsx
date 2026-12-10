"use client";
import Image from "next/image";
import {useEffect,useState} from "react";
import {ArrowUpRight,Check,ShieldCheck,Sparkles} from "lucide-react";
import {useI18n} from "@/lib/i18n";
import type {ShopCatalog,ShopProduct,ShopOrders} from "@/lib/commerce-types";
import {Button} from "@/components/ui/button";
import {Dialog,DialogContent,DialogHeader,DialogTitle,DialogDescription,DialogFooter} from "@/components/ui/dialog";
import {money} from "@/components/commerce-order";
import s from "./shop.module.css";

export function ShopHero({catalog}:{catalog?:ShopCatalog}){
 const {t}=useI18n();
 return <header className={s.hero}><div className={s.heroTop}><Image src={catalog?.icon||"/brand/jianwei-mark.svg"} alt={catalog?.brand||"见微 Emby"} width={44} height={44} unoptimized className={s.brandIcon}/><span>JIANWEI · MEMBERSHIP</span></div><h1>{t("commerce.title")}</h1><p>{t("v8.shopHero")}</p><div className={s.heroBadges}><span><ShieldCheck size={15}/>{t("v8.heroVerify")}</span><span><Sparkles size={15}/>{t("v8.heroDelivery")}</span></div></header>;
}

export function MembershipCatalog({catalog,logged,busy,eligibility,onPurchase}:{catalog?:ShopCatalog;logged:boolean;busy:boolean;eligibility?:ShopOrders;onPurchase:(id:string,channel:string,price:number)=>Promise<void>}){
 const {t}=useI18n();const [kind,setKind]=useState(1),[product,setProduct]=useState<ShopProduct>(),[channel,setChannel]=useState("");
 useEffect(()=>{if(eligibility?.has_emby)setKind(2)},[eligibility?.has_emby]);
 const [now,setNow]=useState(Date.now()/1000);
 useEffect(()=>{const server=catalog?.server_time||Date.now()/1000;const origin=performance.now();const tick=()=>setNow(server+(performance.now()-origin)/1000);tick();if(!catalog?.next_price_change)return;const timer=setInterval(tick,1000);return()=>clearInterval(timer)},[catalog?.server_time,catalog?.next_price_change]);
 const channels=catalog?.channels?.filter(c=>c.enabled)||[];
 const title=(type:number)=>t(type===4?"v10.serviceCategory":type===1?"v8.categoryRegister":type===2?"v8.categoryRenew":"v8.categoryWhite");
 const reason=(p:ShopProduct)=>p.recommendation||t(p.service_id?"v10.serviceReason":p.kind===1?"v8.reasonRegister":p.kind===2?"v8.reasonRenew":"v8.reasonWhite");
 const protectedPurchase=!!eligibility?.protected;
 const eligible=(p:ShopProduct)=>eligibility?.eligible_product_ids?eligibility.eligible_product_ids.includes(p.id):p.service_id?!!eligibility?.eligible_service_products?.includes(p.id):p.kind===1?(!eligibility?.has_emby||!!eligibility.main_membership_missing):p.kind===2?!!eligibility?.has_emby&&!eligibility.main_membership_missing&&!protectedPurchase:!protectedPurchase;
 const blocked=(p:ShopProduct)=>p.service_id?t("v10.serviceIneligible"):p.kind===1?t("v8.alreadyRegistered"):protectedPurchase?t("v8.noPurchaseRequired"):t("v8.registerFirst");
 const inCategory=(p:ShopProduct,k:number)=>k===4?!!p.service_id:!p.service_id&&p.kind===k;
 const soldOut=(p:ShopProduct)=>catalog?.availability?.[p.id]?.unlimited===false&&catalog.availability[p.id].remaining===0;
 const items=catalog?.products.filter(p=>inCategory(p,kind))||[];
 return <section className={s.catalog}>
  <div className={s.categoryTabs} aria-label={t("v8.productCategories")}>{[1,2,3,...(catalog?.products.some(p=>p.service_id)?[4]:[])].map(k=><button key={k} type="button" aria-pressed={kind===k} className={kind===k?s.categoryActive:""} onClick={()=>setKind(k)}>{title(k)}<small>{catalog?.products.filter(p=>inCategory(p,k)).length||0}</small></button>)}</div>
  <p className={s.sub}>{t(kind===4?"v10.serviceReason":kind===1?"v8.reasonRegister":kind===2?"v8.reasonRenew":"v8.reasonWhite")}</p>
  <div className={s.grid}>{items.map(p=><article className={s.product} key={p.id}>
   <div className={s.row}><span className={s.productKind}>{catalog?.identity_titles?.[p.id]||title(p.kind)} · {p.whitelist_action?t(p.whitelist_action==="register"?"commerce.registration":"commerce.renewal"):title(p.kind)}</span><span className={s.duration}>{p.days===-1?t("v13.permanent"):`${p.days} ${t("mini.days")}`}</span></div>
   <h2>{p.name}</h2><SalePrice product={p} now={now}/><div className={s.stockBadge} role="status">{catalog?.availability?.[p.id]?.unlimited?t("v49.unlimitedStock"):catalog?.availability?.[p.id]?t("v49.remainingStock",{count:catalog.availability[p.id].remaining}):t("v49.stockAtCheckout")}</div>
   <p className={s.productReason}><Check size={16}/><span>{reason(p)}</span></p>
   <small className={s.sub}>{t(p.days===-1?"v13.permanentReason":p.days<=31?"v8.reasonMonth":p.days<=100?"v8.reasonQuarter":"v8.reasonLong")}</small>
   {p.kind===2&&(eligibility?.whitelist_until||0)>Date.now()/1000&&<p className={s.sub}>{t("v8.whiteRenewalNote")}</p>}
   <Button disabled={!logged||busy||soldOut(p)} onClick={()=>{setProduct(p);setChannel(catalog?.default_channel||channels[0]?.id||"")}}>{soldOut(p)?t("v49.soldOut"):!logged?t("v8.loginToBuy"):!eligible(p)?blocked(p):t("v8.chooseProduct")}<ArrowUpRight size={16}/></Button>
  </article>)}</div>
  {catalog&&items.length===0&&<p className={s.notice}>{t("v8.categoryEmpty")}</p>}
  <Dialog open={!!product} onOpenChange={open=>{if(!open)setProduct(undefined)}}><DialogContent className="max-h-[88dvh] overflow-y-auto rounded-3xl sm:max-w-lg"><DialogHeader><DialogTitle>{t("v8.checkoutTitle")}</DialogTitle><DialogDescription>{product?.name} · {money(product?.price_cents||0)}</DialogDescription></DialogHeader>
   <fieldset className={s.paymentChoices}><legend>{t("ops.paymentMethods")}</legend><p className="mb-3 text-sm text-muted-foreground">{t("v8.choosePaymentHelp")}</p>{channels.map(c=><label key={c.id} className={channel===c.id?s.paymentSelected:s.paymentChoice}><input type="radio" name="payment-channel" value={c.id} checked={channel===c.id} onChange={()=>setChannel(c.id)}/><span>{c.name}<small>{t(c.kind==="alipay_phrase"?"v8.phraseMethod":"v8.qrMethod")}</small></span></label>)}</fieldset>
   {product&&!eligible(product)&&<p role="status" className={s.notice}>{blocked(product)}</p>}
   <DialogFooter><Button variant="outline" onClick={()=>setProduct(undefined)}>{t("common.cancel")}</Button><Button disabled={busy||!product||!eligible(product)||!channels.some(c=>c.id===channel)} onClick={()=>{if(!product)return;const id=product.id;setProduct(undefined);void onPurchase(id,channel,product.price_cents)}}>{t("commerce.order")}</Button></DialogFooter>
  </DialogContent></Dialog>
 </section>;
}

function SalePrice({product:p,now}:{product:ShopProduct;now:number}){
 const {t}=useI18n();const seconds=Math.max(0,Math.ceil((p.sale?.ends_at||0)-now));
 const duration=`${Math.floor(seconds/86400)}d ${String(Math.floor(seconds/3600)%24).padStart(2,"0")}:${String(Math.floor(seconds/60)%60).padStart(2,"0")}:${String(seconds%60).padStart(2,"0")}`;
 return <div className="my-2 space-y-1"><p className={s.price}>{money(p.price_cents)}{p.sale_active&&<del className="ml-3 text-base font-normal text-muted-foreground" aria-label={t("sale.original")}>{money(p.original_price_cents||0)}</del>}</p>{p.sale_active?<p className="flex flex-wrap items-center gap-2 text-xs text-amber-700 dark:text-amber-300"><span className="rounded-full border border-current/20 px-2 py-1">{p.sale?.label||t("sale.title")}</span><span className="font-mono tabular-nums">{t("sale.until")} {duration}</span></p>:p.sale?.enabled&&(p.sale.starts_at>now)&&<p className="text-xs text-muted-foreground">{t("sale.scheduled")} · {new Date(p.sale.starts_at*1000).toLocaleString()}</p>}</div>
}
