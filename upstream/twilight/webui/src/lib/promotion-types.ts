export type Promotion={id:string;text:string;image:string;url:string;enabled:boolean;show_link:boolean};
export type PromotionSettings={revision:number;enabled:boolean;show_link:boolean;interval_seconds:number;bot_interval_seconds:number;items:Promotion[]};
