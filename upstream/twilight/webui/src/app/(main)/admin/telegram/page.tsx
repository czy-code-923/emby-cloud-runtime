"use client";
import {PromotionHelp} from "@/components/admin/promotion-help";

import {TelegramChatHealth} from "@/components/admin/telegram-chat-health";
import {Input} from "@/components/ui/input";
import {Label} from "@/components/ui/label";
import Link from "next/link";
import {
  AlertTriangle,
  BookOpen,
  CheckCircle2,
  Code2,
  Loader2,
  MessageSquare,
  Send,
  Users,
  WifiOff,
  XCircle,
} from "lucide-react";
import { AdminConfigSections } from "@/components/admin/config-section-editor";
import { Card, CardContent } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { useToast } from "@/hooks/use-toast";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { useState,useCallback } from "react";
import { useAsyncResource } from "@/hooks/use-async-resource";

type BotTestResult = {
  target: string;
  success: boolean;
  error: string | null;
  username?: string;
  bot_id?: number;
  title?: string;
  bot_status?: string;
};

type BotRuntime = {
  polling?: boolean;
  last_ok_at?: number | null;
  last_error_at?: number | null;
  last_error?: string;
};

const TELEGRAM_BASE_FIELDS = [
  "auto_provision", "mini_app_url", "bot_token", "telegram_api_url", "login_enabled", "admin_id", "group_id", "channel_id",
  "force_subscribe", "force_bind_group", "force_bind_channel", "require_group_membership",
  "group_check_concurrency", "group_action_concurrency", "membership_breaker_percent", "membership_breaker_max",
  "ban_on_leave", "auto_enable_rejoined", "enable_tg_panel", "parse_mode",
  "bot_start_text", "bot_group_start_text", "bot_start_title", "bot_start_intro", "bot_bind_prompt_text",
  "bot_help_text", "bot_admin_help_text", "bot_help_header", "bot_help_footer", "bot_about",
] as const;

export default function AdminTelegramPage() {
  const { toast } = useToast();
  const { t } = useI18n();
  const identityLoad=useCallback(async(signal?:AbortSignal)=>{const response=await api.telegramIdentity(signal);if(!response.success||!response.data)throw new Error(response.message);return response.data;},[]);
  const {data:identity,error:identityError,execute:reloadIdentity}=useAsyncResource(identityLoad,{immediate:true,throwOnError:false});
  const [menuPassword,setMenuPassword]=useState("");
  const [publishingMenu,setPublishingMenu]=useState(false);
  const publishMenu=async()=>{setPublishingMenu(true);try{const response=await api.publishMiniApp(menuPassword);if(!response.success)throw new Error(response.message);toast({title:t("jianwei.menuPublished"),variant:"success"});await reloadIdentity();}catch(error){toast({title:t("common.operationFailed"),description:error instanceof Error?error.message:undefined,variant:"destructive"});}finally{setMenuPassword("");setPublishingMenu(false);}};
  const [testing, setTesting] = useState(false);
  const [botResults, setBotResults] = useState<BotTestResult[] | null>(null);
  const [botRuntime, setBotRuntime] = useState<BotRuntime | null>(null);

  const testBot = async () => {
    setTesting(true);
    setBotResults(null);
    setBotRuntime(null);
    try {
      const res = await api.testBotConnectivity();
      if (res.success && res.data) {
        setBotResults(res.data.results);
        setBotRuntime(res.data.runtime || null);
      }
      toast({
        title: res.success ? t("adminTelegram.testSuccess") : t("adminTelegram.testFailed"),
        description: res.message,
        variant: res.success ? "success" : "destructive",
      });
    } catch (err) {
      toast({ title: t("adminTelegram.testFailed"), description: err instanceof Error ? err.message : undefined, variant: "destructive" });
    } finally {
      setTesting(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">{t("adminTelegram.title")}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t("adminTelegram.description")}</p>
        </div>
      </div>

      <Card><CardContent className="space-y-3 p-5"><div className="flex flex-wrap justify-between gap-3"><h2 className="text-lg font-semibold">{t("jianwei.botIdentity")}</h2><Button variant="outline" onClick={()=>void reloadIdentity()}>{t("common.refresh")}</Button></div>
        {identityError?<p role="alert">{identityError}</p>:<><p className="font-medium">{identity?.bot.username?`@${identity.bot.username}`:identity?.bot.configured?t("jianwei.verifyPending"):t("jianwei.noBotToken")}</p><div className="flex flex-wrap gap-2"><Badge variant="outline">{identity?.bot.configured?t("jianwei.tokenSaved"):t("jianwei.noBotToken")}</Badge><Badge variant={identity?.bot.ok?"success":"secondary"}>{identity?.bot.ok?t("jianwei.identityVerified"):t("jianwei.verifyPending")}</Badge><Badge variant={identity?.runtime.polling?"success":"secondary"}>{identity?.runtime.polling?t("jianwei.polling"):t("jianwei.pollingStopped")}</Badge></div><p className="text-sm text-muted-foreground">{t("jianwei.autoBindHint")}</p></>}
        <div className="space-y-3 border-t pt-4"><p className="text-sm text-muted-foreground">{t("jianwei.menuHint")}</p><p className="break-all text-sm">{identity?.mini_app_url||t("jianwei.menuNotPublished")}</p><Label htmlFor="menu-password">{t("network.currentPassword")}</Label><div className="flex flex-col gap-3 sm:flex-row"><Input id="menu-password" type="password" autoComplete="current-password" value={menuPassword} onChange={event=>setMenuPassword(event.target.value)} disabled={publishingMenu}/><Button disabled={publishingMenu||!menuPassword||!identity?.bot.ok} onClick={()=>void publishMenu()}>{t("jianwei.publishMenu")}</Button></div></div>
      </CardContent></Card>
      <TelegramChatHealth/>
      <Card>
        <CardContent className="space-y-4 p-4">
          <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
            <div className="min-w-0">
              <h2 className="flex items-center gap-2 text-base font-semibold">
                <Send className="h-4 w-4" />
                {t("adminTelegram.botTestTitle")}
              </h2>
              <p className="mt-1 text-sm text-muted-foreground">{t("adminTelegram.botTestDescription")}</p>
            </div>
            <Button variant="outline" onClick={() => void testBot()} disabled={testing} className="min-h-10 whitespace-normal leading-tight">
              {testing ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : <Send className="mr-2 h-4 w-4" />}
              {t("adminTelegram.testBot")}
            </Button>
          </div>

          {botRuntime && (
            <div className="grid gap-2 rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground sm:grid-cols-2">
              <div>{t("adminTelegram.pollingLabel")}{botRuntime.polling ? t("adminTelegram.pollingRunning") : t("adminTelegram.pollingStopped")}</div>
              {botRuntime.last_ok_at ? <div>{t("adminTelegram.lastOk")}{new Date(botRuntime.last_ok_at * 1000).toLocaleString()}</div> : null}
              {botRuntime.last_error_at ? <div>{t("adminTelegram.lastErrorAt")}{new Date(botRuntime.last_error_at * 1000).toLocaleString()}</div> : null}
              {botRuntime.last_error ? <div className="break-words text-destructive sm:col-span-2">{t("adminTelegram.lastError")}{botRuntime.last_error}</div> : null}
            </div>
          )}

          {botResults && (
            <div className="space-y-3">
              <div className="grid gap-2 sm:grid-cols-2">
                {botResults.map((result, index) => (
                  <div
                    key={`${result.target}:${index}`}
                    className={`rounded-lg border p-3 ${
                      result.success
                        ? "border-emerald-500/20 bg-emerald-500/5"
                        : "border-destructive/20 bg-destructive/5"
                    }`}
                  >
                    <div className="mb-1 flex items-center gap-2">
                      {result.success ? (
                        <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                      ) : (
                        <XCircle className="h-4 w-4 text-destructive" />
                      )}
                      <span className="font-mono text-sm font-medium">{result.target}</span>
                    </div>
                    {result.error ? (
                      <p className="mt-1 text-xs text-destructive">{result.error}</p>
                    ) : (
                      <p className="mt-1 text-xs text-muted-foreground">
                        {[result.username ? `@${result.username}` : "", result.title || "", result.bot_status ? `${t("adminTelegram.botStatusPrefix")}${result.bot_status}` : ""].filter(Boolean).join(" · ")}
                      </p>
                    )}
                    {result.success && <p className="mt-1 text-xs text-muted-foreground">{t("adminTelegram.sendSuccess")}</p>}
                  </div>
                ))}
              </div>
              <div className="flex items-center gap-2">
                {botResults.every((result) => result.success) ? (
                  <>
                    <CheckCircle2 className="h-5 w-5 text-emerald-500" />
                    <span className="text-sm font-medium text-emerald-500">{t("adminTelegram.allTargetsOk")}</span>
                  </>
                ) : (
                  <>
                    <WifiOff className="h-5 w-5 text-destructive" />
                    <span className="text-sm font-medium text-destructive">{t("adminTelegram.partialTargetsFailed")}</span>
                  </>
                )}
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <div className="grid gap-3 md:grid-cols-2">
        <Link href="/admin/telegram-rebind-requests">
          <Card className="h-full transition-colors hover:border-primary/50 hover:bg-accent/30">
            <CardContent className="flex min-h-[104px] gap-3 p-4">
              <div className="flex h-10 w-10 items-center justify-center rounded-lg bg-primary/10 text-primary">
                <MessageSquare className="h-5 w-5" />
              </div>
              <div className="min-w-0">
                <p className="font-medium leading-tight">{t("adminTelegram.rebindTitle")}</p>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{t("adminTelegram.rebindDescription")}</p>
              </div>
            </CardContent>
          </Card>
        </Link>
        <Link href="/admin/scheduler">
          <Card className="h-full transition-colors hover:border-primary/50 hover:bg-accent/30">
            <CardContent className="flex min-h-[104px] gap-3 p-4">
              <div className="flex h-10 w-10 items-center justify-center rounded-lg bg-primary/10 text-primary">
                <Users className="h-5 w-5" />
              </div>
              <div className="min-w-0">
                <p className="font-medium leading-tight">{t("adminTelegram.rosterTitle")}</p>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{t("adminTelegram.rosterDescription")}</p>
              </div>
            </CardContent>
          </Card>
        </Link>
      </div>

      <Alert className="border-amber-500/40 bg-amber-500/10">
        <AlertTriangle className="h-4 w-4" />
        <AlertTitle>{t("adminTelegram.customCommandNoticeTitle")}</AlertTitle>
        <AlertDescription>{t("adminTelegram.customCommandNotice")}</AlertDescription>
      </Alert>

      <Card>
        <CardContent className="grid gap-3 p-4 md:grid-cols-3">
          <div className="md:col-span-2">
            <h2 className="flex items-center gap-2 text-base font-semibold">
              <Code2 className="h-4 w-4" />
              {t("adminTelegram.customCommandsTitle")}
            </h2>
            <p className="mt-1 text-sm text-muted-foreground">{t("adminTelegram.customCommandsDescription")}</p>
            <div className="mt-3 flex flex-wrap gap-2">
              {["ctx", "args", "user", "reply(text)", "log(text)", "js:"].map((item) => (
                <Badge key={item} variant="outline">{item}</Badge>
              ))}
            </div>
          </div>
          <div className="flex flex-col gap-2 md:justify-self-end">
            <Button asChild variant="default" className="min-h-10 whitespace-normal leading-tight">
              <Link href="/admin/telegram/commands">
                <Code2 className="mr-2 h-4 w-4" />
                {t("adminTelegram.openCommandManager")}
              </Link>
            </Button>
            <Button asChild variant="outline" className="min-h-10 whitespace-normal leading-tight">
              <Link href="/admin/developer">
                <BookOpen className="mr-2 h-4 w-4" />
                {t("adminTelegram.openDeveloperDocs")}
              </Link>
            </Button>
          </div>
        </CardContent>
      </Card>

      <PromotionHelp/>
      <AdminConfigSections
        sectionKeys={["Global", "Telegram"]}
        sectionFieldKeys={{ Global: ["telegram_mode", "force_bind_telegram"], Telegram: [...TELEGRAM_BASE_FIELDS] }}
        title={t("adminTelegram.configTitle")}
        description={t("adminTelegram.configDescription")}
        notice={t("adminTelegram.configNotice")}
      />
    </div>
  );
}
