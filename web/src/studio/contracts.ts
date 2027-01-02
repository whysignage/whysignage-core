import type {Device,Template,MediaAsset,Playlist,TemplateSchedule} from '../types';
export type StudioProps = {can?:(perm:string)=>boolean;easy:boolean;it:boolean;workspace:string;devices:Device[];templates:Template[];media:MediaAsset[];playlists:Playlist[];schedules:TemplateSchedule[];refresh:()=>Promise<void>};
