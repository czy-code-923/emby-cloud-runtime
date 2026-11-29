export type MemberService={id:string;name:string;title?:string;enabled:boolean;library_ids:string[];lines:string[];register_enabled:boolean;renew_enabled:boolean;days:number;points_enabled:boolean;points:number};
export type MemberServices={revision:number;grant_revision?:number;items:MemberService[];libraries:{id:string;name:string}[];libraries_available:boolean};
export type MyServices={items:{id:string;name:string;title?:string;access:boolean;until:number;included:boolean;lines:string[];library_count?:number;registered?:boolean;register_enabled?:boolean;renew_enabled?:boolean;points_enabled:boolean}[]};
export type MemberIdentity={id:string;title:string;active:boolean;until:number;included:boolean};
export type UserIdentities={revision:number;identities:MemberIdentity[];grants:Record<string,number>;services:MemberService[];full_access:boolean;main_membership_missing:boolean};
export function serviceTitle(v:MemberService){return v.title||v.name}
