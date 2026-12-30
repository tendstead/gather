export const restoreProfile = (id: string | null, users: { id: string }[]) =>
  users.some((u) => u.id === id) ? id! : users.length === 1 ? users[0].id : '';
export const mergeSelection = (
  selected: Record<string, boolean>,
  items: { id: string }[],
  selectNew = true
) => Object.fromEntries(items.map((i) => [i.id, selected[i.id] ?? selectNew]));
export const visibleNotifications = <T extends { level: string }>(items: T[], levels: string[]) =>
  items.filter((i) => levels.includes(i.level));
export function shareURL(params: URLSearchParams) {
  for (const key of ['url', 'text', 'title']) {
    const match = params.get(key)?.match(/https?:\/\/[^\s<>"']+/i);
    if (match) {
      try {
        return new URL(match[0]).href;
      } catch {
        /* inspect next share field */
      }
    }
  }
  return '';
}
export interface User {
  id: string;
  name: string;
  default_recipe_id?: string;
}
export interface Recipe {
  id: string;
  user_id?: string;
  name: string;
  mode: 'video' | 'audio';
  audio_format: 'mp3';
  audio_quality: number;
  destination: string;
  filename_template: string;
  embed_thumbnail: boolean;
  embed_metadata: boolean;
  artist_template: string;
  title_template: string;
  cleanup_rules: string[];
}
export interface RecipePreview {
  filename: string;
  artist: string;
  title: string;
  suggestions: { rule: string; before: string; after: string; reason: string }[];
}
export interface Item {
  id: string;
  url: string;
  title: string;
  uploader?: string;
  artist?: string;
  thumbnail?: string;
  duration?: number;
  existing?: boolean;
  subscription_id?: string;
  status?: string;
}
export const failureAdviceDE: Record<string, string> = {
  rate_limit: 'Die Quelle begrenzt die Anfragen. Warte vor dem nächsten Versuch.',
  authentication:
    'Die Quelle erfordert eine Anmeldung oder Bestätigung. Versuche einen öffentlich zugänglichen Link.',
  format: 'Das gewünschte Format ist nicht verfügbar. Versuche ein anderes Rezept.',
  unsupported: 'Dieser Link wird nicht unterstützt. Prüfe die URL und die Downloader-Version.',
  unavailable:
    'Das Medium ist nicht verfügbar. Prüfe, ob der ursprüngliche Link noch funktioniert.',
  forbidden: 'Zugriff verweigert (HTTP 403). Prüfe den Zugriff und die Downloader-Version.',
  network: 'Die Quelle ist nicht erreichbar. Prüfe die Netzwerkverbindung des Servers.',
  storage: 'Der Speicherplatz reicht nicht aus. Gib vor dem nächsten Versuch Speicherplatz frei.',
  processing: 'Die Verarbeitung ist fehlgeschlagen. Prüfe FFmpeg und das gewählte Rezept.',
  execution:
    'Das Medienwerkzeug konnte nicht ausgeführt werden. Prüfe die Serverinstallation und die Ausgabelimits.',
  unknown: 'Das Medienwerkzeug ist fehlgeschlagen. Prüfe die Quelle und die Downloader-Version.'
};
export interface Job {
  error_code?: string;
  failure_stage?: string;
  id: string;
  url: string;
  title?: string;
  recipe_id: string;
  state: string;
  progress: number;
  error?: string;
  mode: string;
  filename?: string;
  file_id?: string;
  bytes?: number;
  created_at: string;
  updated_at: string;
}
export interface File {
  id: string;
  source_url?: string;
  recipe_id?: string;
  title: string;
  artist?: string;
  filename: string;
  path: string;
  path_history?: string[];
  root_id: string;
  size: number;
  status: string;
  temporary: boolean;
  expires_at?: string;
}
export interface Subscription {
  id: string;
  name: string;
  url: string;
  recipe_id: string;
  content: string;
  interval: string;
  mode: string;
  initial: string;
  since?: string;
  paused: boolean;
  next_check?: string;
  last_check?: string;
  error?: string;
}
export interface Notification {
  id: string;
  level: string;
  message: string;
  read: boolean;
  created_at: string;
}
export interface Root {
  id: string;
  name: string;
  path?: string;
  available: boolean;
  writable: boolean;
}
export interface Snapshot {
  users: User[];
  recipes: Recipe[];
  subscriptions: Subscription[];
  inbox: Item[];
  jobs: Job[];
  files: File[];
  notifications: Notification[];
  roots: Root[];
  tools: {
    version: string;
    channel: string;
    updating: boolean;
    last_update?: string;
    error?: string;
  };
  notification_levels: string[];
}
export const emptySnapshot = (): Snapshot => ({
  users: [],
  recipes: [],
  subscriptions: [],
  inbox: [],
  jobs: [],
  files: [],
  notifications: [],
  roots: [],
  tools: { version: '', channel: 'nightly', updating: false },
  notification_levels: ['info', 'warn', 'error']
});
export const blankRecipe = (): Recipe => ({
  id: '',
  name: '',
  mode: 'audio',
  audio_format: 'mp3',
  audio_quality: 0,
  destination: '',
  filename_template: '%(artist)s/%(title)s.%(ext)s',
  embed_thumbnail: true,
  embed_metadata: true,
  artist_template: '%(artist)s',
  title_template: '%(title)s',
  cleanup_rules: ['promotional_suffix', 'matching_artist_prefix', 'whitespace']
});
export const blankSubscription = (): Subscription => ({
  id: '',
  name: '',
  url: '',
  recipe_id: '',
  content: 'both',
  interval: 'daily',
  mode: 'review',
  initial: 'future',
  paused: false
});
export const bytes = (n: number) =>
  n >= 1073741824
    ? `${(n / 1073741824).toFixed(1)} GB`
    : n >= 1048576
      ? `${(n / 1048576).toFixed(1)} MB`
      : `${(n / 1024).toFixed(1)} KB`;
