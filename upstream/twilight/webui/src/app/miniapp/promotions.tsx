"use client";
import Image from "next/image";
import {useEffect,useRef,useState} from "react";
import {ArrowUpRight,ChevronLeft,ChevronRight} from "lucide-react";
import {useI18n} from "@/lib/i18n";
import {sanitizeImageUrl} from "@/lib/safe-url";
import type {Promotion} from "@/lib/promotion-types";

export function Promotions({items,interval=8,onOpen}:{items:Promotion[];interval?:number;onOpen:(url:string)=>void}){
 const {t}=useI18n();const [index,setIndex]=useState(0),[paused,setPaused]=useState(false);const touch=useRef<number>();
 const count=items.length,current=items[index%Math.max(1,count)];
 useEffect(()=>{if(count<2||paused)return;const timer=setInterval(()=>{if(document.visibilityState==="visible")setIndex(i=>(i+1)%count)},Math.max(5,interval)*1000);return()=>clearInterval(timer)},[count,interval,paused]);
 if(!current)return null;
 const move=(n:number)=>setIndex(i=>(i+n+count)%count);
 return <aside aria-label={t("mini.ad")} className="overflow-hidden rounded-3xl border border-white/50 bg-white/65 shadow-sm backdrop-blur-xl dark:bg-slate-900/70" onMouseEnter={()=>setPaused(true)} onMouseLeave={()=>setPaused(false)} onFocus={()=>setPaused(true)} onBlur={e=>{if(!e.currentTarget.contains(e.relatedTarget))setPaused(false)}} onTouchStart={e=>{touch.current=e.touches[0].clientX;setPaused(true)}} onTouchEnd={e=>{if(touch.current!==undefined){const delta=e.changedTouches[0].clientX-touch.current;if(Math.abs(delta)>45)move(delta<0?1:-1)}touch.current=undefined;setPaused(false)}}>
  {current.image&&<Image key={current.image} src={sanitizeImageUrl(current.image)||"/brand/jianwei-panel.png"} alt={current.text||t("mini.ad")} width={1200} height={400} unoptimized className="block aspect-[3/1] w-full bg-sky-50 object-contain dark:bg-slate-950"/>}
  <div className="space-y-3 p-4"><div className="flex items-center justify-between gap-3"><small className="rounded-full bg-sky-100 px-2 py-1 text-sky-800 dark:bg-sky-900 dark:text-sky-100">{t("mini.ad")}</small>{count>1&&<div className="flex items-center gap-2"><button type="button" aria-label={t("commerce.previous")} onClick={()=>move(-1)} className="rounded-full p-2"><ChevronLeft size={16}/></button><small aria-live="polite">{index%count+1} / {count}</small><button type="button" aria-label={t("commerce.next")} onClick={()=>move(1)} className="rounded-full p-2"><ChevronRight size={16}/></button></div>}</div>
  {current.text&&<p className="whitespace-pre-wrap break-words text-sm leading-6">{current.text}</p>}{current.url&&current.show_link&&<button type="button" className="inline-flex min-h-10 items-center gap-2 rounded-xl bg-sky-600 px-4 text-sm text-white" onClick={()=>onOpen(current.url)}>{t("mini.learnMore")}<ArrowUpRight size={15}/></button>}
  </div>
 </aside>
}
