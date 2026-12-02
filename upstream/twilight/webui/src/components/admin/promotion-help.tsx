"use client";
import {useState} from "react";
import {api} from "@/lib/api";
import {useI18n} from "@/lib/i18n";
import {Button} from "@/components/ui/button";
export function PromotionHelp(){const {t}=useI18n();const [busy,setBusy]=useState(false),[notice,setNotice]=useState("");async function example(){setBusy(true);try{const r=await api.promotionExample();setNotice(r.message)}catch(e){setNotice(e instanceof Error?e.message:String(e))}finally{setBusy(false)}}return <section className="space-y-3 rounded-2xl border bg-card p-4"><h2 className="font-medium">{t("v19.promotionTitle")}</h2><p className="text-sm text-muted-foreground">{t("v19.promotionHelp")}</p><a className="text-sm text-primary" href="https://core.telegram.org/api/sponsored-messages" target="_blank" rel="noreferrer">{t("v19.telegramDocs")} ↗</a><div><Button variant="outline" disabled={busy} onClick={()=>void example()}>{t("v19.promotionExample")}</Button></div>{notice&&<p role="status" className="text-sm">{notice}</p>}</section>}
