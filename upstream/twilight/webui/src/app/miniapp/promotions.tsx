"use client";
import Image from "next/image";
import {useEffect,useRef,useState} from "react";
import {ArrowUpRight,ChevronLeft,ChevronRight} from "lucide-react";
import {useI18n} from "@/lib/i18n";
import {sanitizeImageUrl} from "@/lib/safe-url";
import type {Promotion} from "@/lib/promotion-types";
import styles from "./promotions.module.css";

export function Promotions({items,interval=8,onOpen}:{items:Promotion[];interval?:number;onOpen:(url:string)=>void}){
 const {t}=useI18n();const [index,setIndex]=useState(0),[paused,setPaused]=useState(false);const touch=useRef<{x:number;y:number}>();
 const holdUntil=useRef(0),swiped=useRef(false);
 const count=items.length,current=items[index%Math.max(1,count)];
 useEffect(()=>{if(count<2||paused)return;const timer=setInterval(()=>{if(document.visibilityState==="visible"&&Date.now()>=holdUntil.current)setIndex(i=>(i+1)%count)},Math.max(5,interval)*1000);return()=>clearInterval(timer)},[count,interval,paused]);
 if(!current)return null;
 const move=(n:number)=>{holdUntil.current=Date.now()+Math.max(15,interval)*1000;setIndex(i=>(i+n+count)%count)};
 return <aside aria-label={t("mini.ad")} className={styles.card} onMouseEnter={()=>setPaused(true)} onMouseLeave={()=>setPaused(false)} onFocus={()=>setPaused(true)} onBlur={e=>{if(!e.currentTarget.contains(e.relatedTarget))setPaused(false)}} onTouchStart={e=>{touch.current={x:e.touches[0].clientX,y:e.touches[0].clientY};swiped.current=false}} onTouchEnd={e=>{if(touch.current){const dx=e.changedTouches[0].clientX-touch.current.x,dy=e.changedTouches[0].clientY-touch.current.y;if(Math.abs(dx)>45&&Math.abs(dx)>Math.abs(dy)){swiped.current=true;move(dx<0?1:-1)}}touch.current=undefined}} onTouchCancel={()=>{touch.current=undefined}} onClickCapture={e=>{if(swiped.current){e.preventDefault();e.stopPropagation();swiped.current=false}}}>
  <div className={styles.visual}>
   {current.image&&<Image key={current.image} src={sanitizeImageUrl(current.image)||"/brand/jianwei-panel.png"} alt={current.text||t("mini.ad")} width={1200} height={400} unoptimized className={styles.image}/>}
   {count>1&&<div className={current.image?styles.navigation:styles.textNavigation}><button type="button" aria-label={t("commerce.previous")} onClick={()=>move(-1)}><ChevronLeft size={16}/></button><small aria-live="polite">{index%count+1} / {count}</small><button type="button" aria-label={t("commerce.next")} onClick={()=>move(1)}><ChevronRight size={16}/></button></div>}
  </div>
  <div className={styles.body}><div className={styles.copy}><small className={styles.label}>{t("mini.ad")}</small>{current.text&&<p title={current.text}>{current.text}</p>}</div>{current.url&&current.show_link&&<button type="button" className={styles.action} onClick={()=>onOpen(current.url)}>{t("mini.learnMore")}<ArrowUpRight size={14}/></button>}</div>
 </aside>
}
