"use client";
import {ArrowUpRight,Clapperboard,ShieldCheck} from "lucide-react";
import {Card,CardContent,CardHeader,CardTitle} from "@/components/ui/card";
import {Button} from "@/components/ui/button";
import {useI18n} from "@/lib/i18n";

export default function MediaManagerPage(){
 const {t}=useI18n();
 return <div className="space-y-6"><div><h1 className="text-2xl font-semibold">{t("mediaManager.title")}</h1><p className="mt-2 text-sm text-muted-foreground">{t("mediaManager.description")}</p></div><Card className="max-w-2xl"><CardHeader><CardTitle className="flex items-center gap-2"><Clapperboard size={21}/>{t("mediaManager.privateTitle")}</CardTitle></CardHeader><CardContent className="space-y-5"><p className="text-sm text-muted-foreground">{t("mediaManager.privateHint")}</p><Button asChild><a href="/api/v2/admin/media-manager/" target="_blank" rel="noopener noreferrer">{t("mediaManager.openPrivate")}<ArrowUpRight size={16}/></a></Button><p className="flex items-start gap-2 text-xs text-muted-foreground"><ShieldCheck size={16}/>{t("mediaManager.securityHint")}</p></CardContent></Card></div>;
}
