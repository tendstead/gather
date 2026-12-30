# Gather API

JSON requests under `/api`. Mutations require `Content-Type: application/json`
and `X-Gather-Request: 1`; reject cross-origin writes. `X-Gather-User` selects an
organizational user profile, not authenticated identity. Errors are `{error: string}`.
Identifiers are strings, dates ISO 8601, sizes bytes; absent data is null/omitted.

## Snapshot and entities

`GET /api/state` returns `{users: User[], recipes: Recipe[], subscriptions:
Subscription[], inbox: InboxItem[], jobs: Job[], files: File[], notifications:
Notification[], roots: Root[], tools: ToolStatus, notification_levels: string[]}`.
Profiles/roots/shared files are global; other resources are filtered to selected
user. Without a selected user return users/roots/tools and empty personal arrays.

- User: `{id,name,default_recipe_id?}`.
- Recipe: `{id,user_id,name,mode:"video"|"audio",audio_format:"mp3",audio_quality:number,destination:string,filename_template:string,embed_thumbnail:boolean,embed_metadata:boolean,artist_template:string,title_template:string,cleanup_rules:string[]}`. Destination is a named root plus optional relative subfolder (root/subfolder). Rules: `promotional_suffix`, `matching_artist_prefix`, `whitespace`.
- Root: `{id,name,path?,available:boolean,writable:boolean}`; deployment config owns paths.
- Subscription: `{id,user_id,name,url,recipe_id,content:"videos"|"shorts"|"both",interval:"daily"|"weekly"|"monthly",mode:"review"|"automatic",initial:"future"|"all"|"since"|"select",since?:string,paused:boolean,next_check?:string,last_check?:string,error?:string}`.
- MediaItem: `{id,url,title,uploader?,artist?,track?,duration?:number,thumbnail?:string,kind?:string,filesize?:number,existing?:boolean}`.
- InboxItem: MediaItem plus `{subscription_id,user_id,status:"pending"|"dismissed"|"queued"|"skipped"}`.
- Job: `{id,user_id,url,title?,recipe_id,state,progress:number,error?,error_code?,failure_stage?,created_at,updated_at,mode:"archive"|"browser",filename?,file_id?,bytes?:number}`. State queued/running/postprocessing/finalizing/completed/failed/cancelled/skipped.
- File: `{id,source_id?,source_url?,recipe_id?,title,artist?,filename,path,root_id,size:number,status:"present"|"missing"|"unavailable",duration?:number,temporary:boolean,expires_at?:string}`.
- Notification: `{id,user_id,level:"debug"|"info"|"warn"|"error",message,created_at,read:boolean,job_id?,subscription_id?}`.
- ToolStatus: `{version:string,channel:"nightly"|"stable",updating:boolean,last_update?:string,error?:string}`.

## Mutations

POST `/api/users` `{name}` returns User (creates starter recipes). PUT `/api/users/{id}` `{name?,default_recipe_id?}`.
POST `/api/recipes` Recipe without id/user_id returns Recipe; PUT `/api/recipes/{id}` same editable fields; DELETE archives only unused recipes. Default recipes and recipes referenced by subscriptions, files or download history must be kept/edited to preserve retries and redownloads.
POST `/api/preview` `{url,recipe_id?}` returns `{items:MediaItem[],playlist:boolean}`. Metadata discovery can be asynchronous: response `{discovery_id,state:"queued"}` and poll GET `/api/discoveries/{id}` for `{state,items,playlist,error?}`. UI supports both. Thumbnail URL is `/api/thumbnails?url=<encoded upstream URL>`; it loads independently and failures do not block selection.
POST `/api/recipes/preview` `{recipe_id?,recipe?:Recipe,item:MediaItem}` returns `{filename,artist,title,suggestions:[{rule,before,after,reason}]}`.
POST `/api/jobs` `{urls:string[],recipe_id,mode:"archive"|"browser",keep:boolean,filename?:string,destination?:string,redownload?:boolean}` returns `{jobs:Job[],conflicts?:[{url,path,reason}]}`; conflict status 409 includes same conflict detail. Optional `Idempotency-Key` makes repeat submissions safe.
POST `/api/jobs/{id}/cancel` or `/retry` `{}`. GET `/api/jobs/{id}/file` is a normal browser attachment, waiting for readiness or returning an actionable status. Support ranges for completed files.
POST `/api/subscriptions` editable Subscription fields; PUT `/api/subscriptions/{id}` updates; DELETE removes; POST `/api/subscriptions/{id}/check` `{}` schedules discovery.
POST `/api/inbox/{id}/download` or `/dismiss` `{}`.
POST `/api/library/scan` `{}` queues reconciliation; POST `/api/files/{id}/search` `{}` queues search; POST `/api/files/{id}/redownload` `{recipe_id?}` explicitly replaces after validation. GET `/api/files/{id}/download` delivers present permanent media.
POST `/api/files/{id}/metadata/preview` `{artist?,title?}` returns `{before,after}`; POST same path without `/preview` applies explicit MP3 tag update; POST `/api/files/{id}/rename` `{filename}` for explicit same-directory renaming.
POST `/api/notifications/read` `{ids?:string[],all?:boolean}`; PUT `/api/notifications/preferences` `{levels:string[]}`.
POST `/api/tools/update` `{channel?:"nightly"|"stable"}`; POST `/api/tools/rollback` `{}`. Updates queue independently of media work.
POST `/api/recipes/{id}/redownload/estimate` `{}` returns `{count,current_bytes,estimated_bytes,unknown_count,additional_bytes}`; POST `/api/recipes/{id}/redownload` `{confirmed:true}` starts explicit batch.
GET `/api/events` SSE is an optional snapshot-change hint; frontend polling is a fallback.
GET `/api/health` liveness; GET `/api/ready` DB readiness. `/share?url=&text=&title=` redirects to the prefilled form without queuing a download.

File links may carry `?user=<id>` because native browser attachment requests cannot
set profile headers. This is not an authentication token. Filesystem locations,
raw tool output and credentials must never be accepted as arbitrary executable options.

## Naming and progress

Templates use a bounded yt-dlp-style syntax: `%(title)s`, `%(artist)s`,
`%(uploader)s`, `%(id)s`, `%(upload_date)s`, and `%(ext)s`. Relative `/` separators
create subfolders; arbitrary expressions, absolute paths and traversal are rejected.
Example Music filename: `%(artist)s - %(title)s.%(ext)s`. Author/title templates
use the same fields. Preview returns the actual interpreted values, not a guess.
Job progress is a percentage in the range 0–100, not a fraction.

Scheduled subscription sources are YouTube channel URLs (videos, Shorts or both)
and ARD Mediathek season URLs (`/serie/<name>/staffel-<n>/<collection-id>/<n>`,
content `videos`). ARD URLs are passed unchanged to yt-dlp; Gather does not scrape
ARD or implement its media downloader. Each season is a separate subscription.
First-check options, per-subscription schedules and review/automatic mode apply
to both sources. Flat listings without publication dates are offered for review
when using the initial “since a date” option. Stable ARD episode CRIDs reconcile
listing entries, full extraction and source URLs in imported files.
