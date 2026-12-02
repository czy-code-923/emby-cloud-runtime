"use client";
import {useState} from "react";
import {Eye,EyeOff} from "lucide-react";
import {Input,type InputProps} from "@/components/ui/input";
import {useI18n} from "@/lib/i18n";
export function CredentialInput(props:InputProps){
 const [visible,setVisible]=useState(false);const {t}=useI18n();
 if(props.type!=="password")return <Input {...props}/>;
 return <span className="relative block"><Input {...props} type={visible?"text":"password"} className={`${props.className||""} pr-12`}/><button type="button" className="absolute right-1 top-1 flex h-8 w-9 items-center justify-center rounded-md hover:bg-muted" aria-label={t(visible?"mediaManager.hideInput":"mediaManager.showInput")} aria-pressed={visible} onClick={()=>setVisible(!visible)}>{visible?<EyeOff size={16}/>:<Eye size={16}/>}</button></span>;
}
