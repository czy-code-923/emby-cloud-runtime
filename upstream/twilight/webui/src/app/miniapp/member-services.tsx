"use client";
import {useCallback,useState} from "react";
import {api} from "@/lib/api";
import {useI18n} from "@/lib/i18n";
import {useAsyncResource} from "@/hooks/use-async-resource";
import type {MyServices} from "@/lib/member-services";
import s from "./miniapp.module.css";
export function MemberServices({revision,onRedeem,onPoints}:{revision:number;onRedeem?:()=>void;onPoints?:()=>void}){const {t}=useI18n();const [notice,setNotice]=useState("");const load=useCallback(async(signal?:AbortSignal)=>{void revision;const r=await api.myMemberServices<MyServices>(signal);if(!r.success||!r.data)throw new Error(r.message);return r.data},[revision]);const state=useAsyncResource(load,{throwOnError:false});if(!state.data?.items.length&&!state.error)return null;
 return <section className={s.glass}><h3>{t("v14.identitiesTitle")}</h3><p className={s.muted}>{t("v14.memberIdentityHelp")}</p>{(notice||state.error)&&<p role="status">{notice||state.error}</p>}{state.data?.items.map(v=><details className={s.glass} key={v.id}><summary>{v.title||v.name} · {t(v.access?"v9.accessGranted":"v9.accessRequired")}</summary><p className={s.muted}>{v.included?t("v9.included"):v.until>0?new Date(v.until*1000).toLocaleString():t("v9.useServiceCode")}</p><p className={s.muted}>{t("v14.librariesCount",{count:v.library_count||0})} · {t("v14.linesCount",{count:v.lines.length})}</p>{v.access&&v.lines.map(line=><button key={line} className={s.secondary} onClick={()=>void navigator.clipboard.writeText(line).then(()=>setNotice(t("common.copied"))).catch(()=>setNotice(t("ops.copyHelp")))}>{t("mini.copy")} · {line}</button>)}{!v.included&&<div className={s.grid}><button className={s.secondary} disabled={v.registered?!v.renew_enabled:!v.register_enabled} onClick={onRedeem}>{t(v.registered?"v9.renewCodes":"v9.registerCodes")}</button>{v.points_enabled&&<button className={s.secondary} onClick={onPoints}>{t("ops.pointsShop")}</button>}</div>}</details>)}</section>
}
