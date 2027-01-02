const MIN_SECONDS = 1;
const MAX_SECONDS = 86_400;
const MAX_URL_LENGTH = 4_096;
const MAX_PARAM_VALUE_LENGTH = 2_048;
const MIN_SLIDES_DELAY_MS = 1_000;
const MAX_SLIDES_DELAY_MS = 300_000;
const DEFAULT_MAX_SLIDES_DELAY_MS = 60_000;

const EMPTY_PARAMS: ReadonlySet<string> = new Set();

const SENSITIVE_PARAM_NAMES: ReadonlySet<string> = new Set([
  "access_token",
  "accesstoken",
  "api_key",
  "apikey",
  "auth",
  "authorization",
  "authuser",
  "bearer",
  "client_secret",
  "code",
  "cookie",
  "credential",
  "credentials",
  "embed_token",
  "embedtoken",
  "h",
  "id_token",
  "jwt",
  "key",
  "login",
  "oauth",
  "pass",
  "passwd",
  "password",
  "private_key",
  "pwd",
  "refresh_token",
  "secret",
  "session",
  "session_id",
  "sessionid",
  "sid",
  "sig",
  "signature",
  "sso",
  "ticket",
  "token",
  "user",
  "username",
  "usp",
]);

const NOTION_RESERVED_WORKSPACES: ReadonlySet<string> = new Set([
  "admin",
  "api",
  "app",
  "auth",
  "cdn",
  "login",
  "mail",
  "static",
  "status",
  "www",
]);

const FACEBOOK_RESERVED_SEGMENTS: ReadonlySet<string> = new Set([
  "about",
  "admin",
  "ads",
  "ajax",
  "api",
  "bookmarks",
  "business",
  "careers",
  "checkpoint",
  "developers",
  "dialog",
  "edit",
  "events",
  "friends",
  "gaming",
  "groups",
  "help",
  "home.php",
  "index.php",
  "l.php",
  "legal",
  "login",
  "login.php",
  "marketplace",
  "messages",
  "notifications",
  "oauth",
  "permalink.php",
  "photo",
  "photo.php",
  "plugins",
  "policies",
  "privacy",
  "profile.php",
  "recover",
  "reel",
  "reels",
  "settings",
  "share.php",
  "sharer.php",
  "stories",
  "story.php",
  "tr",
  "watch",
]);

const MONDAY_ALLOWED_REGIONS: ReadonlySet<string> = new Set([
  "use1",
  "euc1",
  "apse2",
]);

const SLIDES_ALLOWED_PARAMS: ReadonlySet<string> = new Set([
  "delayms",
  "loop",
  "rm",
  "start",
]);

const SLIDES_RM_VALUES: ReadonlySet<string> = new Set([
  "demo",
  "full",
  "minimal",
]);

const CANVA_ALLOWED_PARAMS: ReadonlySet<string> = new Set(["embed"]);

const YOUTUBE_WATCH_PARAMS: ReadonlySet<string> = new Set([
  "index",
  "list",
  "start",
  "t",
  "v",
]);

const YOUTUBE_VIDEO_PARAMS: ReadonlySet<string> = new Set([
  "list",
  "start",
  "t",
]);

const YOUTUBE_PLAYLIST_PARAMS: ReadonlySet<string> = new Set(["list"]);

const YOUTUBE_EMBED_VIDEO_PARAMS: ReadonlySet<string> = new Set([
  "autoplay",
  "controls",
  "list",
  "loop",
  "mute",
  "playlist",
  "playsinline",
  "rel",
  "start",
  "t",
]);

const YOUTUBE_EMBED_PLAYLIST_PARAMS: ReadonlySet<string> = new Set([
  "autoplay",
  "controls",
  "list",
  "loop",
  "mute",
  "playsinline",
  "rel",
]);

const VIMEO_PAGE_PARAMS: ReadonlySet<string> = new Set(["t"]);

const VIMEO_PLAYER_PARAMS: ReadonlySet<string> = new Set([
  "autopause",
  "autoplay",
  "background",
  "byline",
  "controls",
  "dnt",
  "loop",
  "muted",
  "portrait",
  "t",
  "title",
]);

const TABLEAU_ALLOWED_PARAMS: ReadonlySet<string> = new Set([
  ":embed",
  ":language",
  ":showVizHome",
  ":tabs",
  ":toolbar",
  "publish",
]);

const POWERBI_ALLOWED_PARAMS: ReadonlySet<string> = new Set([
  "chromeless",
  "filterPaneEnabled",
  "navContentPaneEnabled",
  "pageName",
  "r",
]);

const NOTION_ALLOWED_PARAMS: ReadonlySet<string> = new Set(["pvs", "v"]);

const TRAFFIC_ALLOWED_PARAMS: ReadonlySet<string> = new Set(["hl", "pb"]);

const TIKTOK_PLAYER_PARAMS: ReadonlySet<string> = new Set([
  "autoplay",
  "closed_caption",
  "controls",
  "description",
  "fullscreen_button",
  "loop",
  "music_info",
  "native_context_menu",
  "play_button",
  "progress_bar",
  "rel",
  "timestamp",
  "volume_control",
]);

const FACEBOOK_PLUGIN_PARAMS: ReadonlySet<string> = new Set([
  "adapt_container_width",
  "height",
  "hide_cover",
  "href",
  "show_facepile",
  "small_header",
  "tabs",
  "width",
]);

const MONDAY_ALLOWED_PARAMS: ReadonlySet<string> = new Set(["r"]);

const BOOLEAN_STRING_VALUES: ReadonlySet<string> = new Set(["true", "false"]);
const BINARY_FLAG_VALUES: ReadonlySet<string> = new Set(["0", "1"]);
const FLAG_OR_BOOLEAN_VALUES: ReadonlySet<string> = new Set([
  "0",
  "1",
  "true",
  "false",
]);

export type EmbedKind =
  | "canva"
  | "slides"
  | "youtube"
  | "vimeo"
  | "looker"
  | "tableau"
  | "powerbi"
  | "notion"
  | "postermywall"
  | "adobe"
  | "traffic"
  | "tiktok"
  | "instagram"
  | "facebook"
  | "monday";

type EmbedBuilder = (url: URL, seconds: number) => string;

function validateSeconds(seconds: number): number {
  if (
    typeof seconds !== "number" ||
    !Number.isFinite(seconds) ||
    !Number.isInteger(seconds) ||
    seconds < MIN_SECONDS ||
    seconds > MAX_SECONDS
  ) {
    throw new Error(
      `Invalid duration: seconds must be an integer between ${MIN_SECONDS} and ${MAX_SECONDS}`,
    );
  }
  return seconds;
}

function parseSafeHttpsUrl(
  raw: string,
  allowFragment: boolean,
): URL {
  if (typeof raw !== "string") {
    throw new Error("URL input must be a string");
  }
  const trimmed = raw.trim();
  if (trimmed.length === 0 || trimmed.length > MAX_URL_LENGTH) {
    throw new Error("URL must be non-empty and within maximum allowed length");
  }
  if (/[\u0000-\u001F\u007F]/.test(trimmed)) {
    throw new Error("URL must not contain control characters");
  }
  if (/\s/.test(trimmed)) {
    throw new Error("URL must not contain whitespace");
  }
  if (trimmed.includes("\\")) {
    throw new Error("URL must not contain backslashes");
  }
  if (!/^https:\/\//i.test(trimmed)) {
    throw new Error("URL must use HTTPS with an explicit authority");
  }

  const afterScheme = trimmed.slice("https://".length);
  const boundaryIdx = afterScheme.search(/[/?#]/);
  const authority =
    boundaryIdx === -1 ? afterScheme : afterScheme.slice(0, boundaryIdx);
  const remainder = boundaryIdx === -1 ? "" : afterScheme.slice(boundaryIdx);

  if (authority.length === 0) {
    throw new Error("URL authority must not be empty");
  }
  if (authority.includes("@")) {
    throw new Error("Embedded credentials are not allowed in URL");
  }
  if (authority.includes("[") || authority.includes("]")) {
    throw new Error("IP literal hosts are not allowed");
  }
  if (authority.includes(":") && !/:443$/.test(authority)) {
    throw new Error("Nonstandard ports are not allowed");
  }

  const queryOrHashIdx = remainder.search(/[?#]/);
  const rawPath =
    queryOrHashIdx === -1 ? remainder : remainder.slice(0, queryOrHashIdx);

  if (rawPath.split("/").some(part => part === "." || part === "..")) throw new Error("Invalid path segment");
  if (rawPath.includes("//")) {
    throw new Error("Duplicate slashes in URL path are not allowed");
  }
  if (/%(?:2e|2f|5c|00)/i.test(rawPath)) {
    throw new Error("Encoded path traversal or delimiter characters are not allowed");
  }

  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new Error("Malformed URL");
  }

  if (parsed.protocol !== "https:") {
    throw new Error("Only HTTPS URLs are allowed");
  }
  if (parsed.username !== "" || parsed.password !== "") {
    throw new Error("Embedded credentials are not allowed in URL");
  }
  if (parsed.port !== "") {
    throw new Error("Nonstandard ports are not allowed");
  }
  if (parsed.hostname.endsWith(".")) {
    throw new Error("Trailing dot hostnames are not allowed");
  }
  if (!allowFragment && (parsed.hash !== "" || trimmed.includes("#"))) {
    throw new Error("URL fragments are not allowed for this embed kind");
  }

  const segments = parsed.pathname.split("/");
  for (const segment of segments) {
    if (segment === "." || segment === "..") {
      throw new Error("Path traversal segments are not allowed");
    }
  }

  return parsed;
}

function parseQueryParams(
  url: URL,
  allowed: ReadonlySet<string>,
): Map<string, string> {
  const result = new Map<string, string>();
  for (const [key, value] of url.searchParams.entries()) {
    const lowerKey = key.toLowerCase();
    if (SENSITIVE_PARAM_NAMES.has(lowerKey)) {
      throw new Error(`Sensitive query parameter is not allowed: ${key}`);
    }
    if (!allowed.has(key)) {
      throw new Error(`Unrecognized query parameter: ${key}`);
    }
    if (result.has(key)) {
      throw new Error(`Duplicate query parameter: ${key}`);
    }
    if (value.length > MAX_PARAM_VALUE_LENGTH) {
      throw new Error(`Query parameter value exceeds limit: ${key}`);
    }
    result.set(key, value);
  }
  return result;
}

function assertAllowedHost(
  url: URL,
  allowedHosts: ReadonlySet<string>,
  kind: EmbedKind,
): string {
  const host = url.hostname.toLowerCase();
  if (!allowedHosts.has(host)) {
    throw new Error(`Unsupported host for ${kind}: ${host}`);
  }
  return host;
}

function assertParamInSet(
  params: Map<string, string>,
  key: string,
  allowedValues: ReadonlySet<string>,
): string | undefined {
  const val = params.get(key);
  if (val === undefined) {
    return undefined;
  }
  if (!allowedValues.has(val)) {
    throw new Error(`Invalid value for query parameter ${key}`);
  }
  return val;
}

function parseBoundedDuration(rawTime: string): number {
  if (/^[0-9]{1,6}$/.test(rawTime)) {
    const numeric = Number.parseInt(rawTime, 10);
    if (!Number.isSafeInteger(numeric) || numeric < 0 || numeric > MAX_SECONDS) {
      throw new Error("Time parameter is out of allowed bounds");
    }
    return numeric;
  }

  const match = /^(?:([0-9]{1,3})h)?(?:([0-9]{1,4})m)?(?:([0-9]{1,6})s)?$/i.exec(
    rawTime,
  );
  if (match === null) {
    throw new Error("Invalid time parameter format");
  }

  const hoursStr = match[1];
  const minutesStr = match[2];
  const secondsStr = match[3];
  if (
    hoursStr === undefined &&
    minutesStr === undefined &&
    secondsStr === undefined
  ) {
    throw new Error("Empty time parameter");
  }

  const hours = hoursStr === undefined ? 0 : Number.parseInt(hoursStr, 10);
  const minutes =
    minutesStr === undefined ? 0 : Number.parseInt(minutesStr, 10);
  const secs = secondsStr === undefined ? 0 : Number.parseInt(secondsStr, 10);
  const total = hours * 3_600 + minutes * 60 + secs;

  if (!Number.isSafeInteger(total) || total < 0 || total > MAX_SECONDS) {
    throw new Error("Time parameter is out of allowed bounds");
  }
  return total;
}

function parseBoundedIntString(
  value: string,
  min: number,
  max: number,
  label: string,
): number {
  if (!/^[0-9]{1,7}$/.test(value)) {
    throw new Error(`Invalid numeric value for ${label}`);
  }
  const parsed = Number.parseInt(value, 10);
  if (!Number.isSafeInteger(parsed) || parsed < min || parsed > max) {
    throw new Error(`${label} must be between ${min} and ${max}`);
  }
  return parsed;
}

function buildCanvaEmbed(url: URL): string {
  assertAllowedHost(url, new Set(["www.canva.com", "canva.com"]), "canva");
  const params = parseQueryParams(url, CANVA_ALLOWED_PARAMS);
  const embedParam = params.get("embed");
  if (
    embedParam !== undefined &&
    embedParam !== "" &&
    embedParam !== "1" &&
    embedParam !== "true"
  ) {
    throw new Error("Invalid embed query parameter for Canva");
  }

  const match =
    /^\/design\/([A-Za-z0-9_-]{6,64})(?:\/([A-Za-z0-9_-]{6,64}))?\/view\/?$/.exec(
      url.pathname,
    );
  if (match === null) {
    throw new Error("Canva URL must be a public /design/.../view link");
  }
  const designId = match[1];
  const shareToken = match[2];
  if (designId === undefined) {
    throw new Error("Missing Canva design identifier");
  }

  return shareToken !== undefined
    ? `https://www.canva.com/design/${designId}/${shareToken}/view?embed`
    : `https://www.canva.com/design/${designId}/view?embed`;
}

function buildSlidesEmbed(url: URL, seconds: number): string {
  assertAllowedHost(url, new Set(["docs.google.com"]), "slides");
  const params = parseQueryParams(url, SLIDES_ALLOWED_PARAMS);

  const match =
    /^\/presentation\/d\/e\/([A-Za-z0-9_-]{16,200})\/(pub|embed)\/?$/.exec(
      url.pathname,
    );
  if (match === null || match[1] === undefined) {
    throw new Error(
      "Google Slides URL must be a published /presentation/d/e/.../pub link",
    );
  }
  const publishedId = match[1];

  const start =
    assertParamInSet(params, "start", BOOLEAN_STRING_VALUES) ?? "true";
  const loop =
    assertParamInSet(params, "loop", BOOLEAN_STRING_VALUES) ?? "true";
  const rm = assertParamInSet(params, "rm", SLIDES_RM_VALUES);

  const delayRaw = params.get("delayms");
  const delayMs =
    delayRaw !== undefined
      ? parseBoundedIntString(
          delayRaw,
          MIN_SLIDES_DELAY_MS,
          MAX_SLIDES_DELAY_MS,
          "delayms",
        )
      : Math.min(seconds * 1_000, DEFAULT_MAX_SLIDES_DELAY_MS);

  const query = new URLSearchParams({
    start,
    loop,
    delayms: String(delayMs),
  });
  if (rm !== undefined) {
    query.set("rm", rm);
  }

  return `https://docs.google.com/presentation/d/e/${publishedId}/embed?${query.toString()}`;
}

function parseYoutubeStartTime(params: Map<string, string>): number {
  const tParam = params.get("t");
  const startParam = params.get("start");
  if (tParam !== undefined && startParam !== undefined) {
    throw new Error("YouTube URL must not specify both t and start parameters");
  }
  if (startParam !== undefined) {
    return parseBoundedIntString(startParam, 0, MAX_SECONDS, "start");
  }
  if (tParam !== undefined) {
    return parseBoundedDuration(tParam);
  }
  return 0;
}

function validateYoutubePlaylistId(rawList: string): string {
  if (!/^[A-Za-z0-9_-]{12,64}$/.test(rawList)) {
    throw new Error("Invalid YouTube playlist identifier");
  }
  return rawList;
}

function buildYoutubeEmbed(url: URL): string {
  const host = assertAllowedHost(
    url,
    new Set([
      "www.youtube.com",
      "youtube.com",
      "m.youtube.com",
      "www.youtube-nocookie.com",
      "youtube-nocookie.com",
      "youtu.be",
    ]),
    "youtube",
  );

  let videoId: string | undefined;
  let playlistId: string | undefined;
  let startSeconds = 0;

  if (host === "youtu.be") {
    const match = /^\/([A-Za-z0-9_-]{11})\/?$/.exec(url.pathname);
    if (match === null || match[1] === undefined) {
      throw new Error("Invalid youtu.be video URL");
    }
    videoId = match[1];
    const params = parseQueryParams(url, YOUTUBE_VIDEO_PARAMS);
    const listParam = params.get("list");
    if (listParam !== undefined) {
      playlistId = validateYoutubePlaylistId(listParam);
    }
    startSeconds = parseYoutubeStartTime(params);
  } else if (
    url.pathname === "/embed/videoseries" ||
    url.pathname === "/embed/videoseries/"
  ) {
    const params = parseQueryParams(url, YOUTUBE_EMBED_PLAYLIST_PARAMS);
    for (const flagKey of [
      "autoplay",
      "controls",
      "loop",
      "mute",
      "playsinline",
      "rel",
    ]) {
      assertParamInSet(params, flagKey, BINARY_FLAG_VALUES);
    }
    const listParam = params.get("list");
    if (listParam === undefined) {
      throw new Error("YouTube videoseries embed requires a list parameter");
    }
    playlistId = validateYoutubePlaylistId(listParam);
  } else if (url.pathname.startsWith("/embed/")) {
    const match = /^\/embed\/([A-Za-z0-9_-]{11})\/?$/.exec(url.pathname);
    if (match === null || match[1] === undefined) {
      throw new Error("Invalid YouTube embed video identifier");
    }
    videoId = match[1];
    const params = parseQueryParams(url, YOUTUBE_EMBED_VIDEO_PARAMS);
    for (const flagKey of [
      "autoplay",
      "controls",
      "loop",
      "mute",
      "playsinline",
      "rel",
    ]) {
      assertParamInSet(params, flagKey, BINARY_FLAG_VALUES);
    }
    const playlistParam = params.get("playlist");
    if (playlistParam !== undefined && playlistParam !== videoId) {
      throw new Error("YouTube embed playlist parameter must match video ID");
    }
    const listParam = params.get("list");
    if (listParam !== undefined) {
      playlistId = validateYoutubePlaylistId(listParam);
    }
    startSeconds = parseYoutubeStartTime(params);
  } else if (
    host === "www.youtube-nocookie.com" ||
    host === "youtube-nocookie.com"
  ) {
    throw new Error("youtube-nocookie.com URLs must use an /embed/ path");
  } else if (url.pathname === "/watch") {
    const params = parseQueryParams(url, YOUTUBE_WATCH_PARAMS);
    const vParam = params.get("v");
    if (vParam === undefined || !/^[A-Za-z0-9_-]{11}$/.test(vParam)) {
      throw new Error("YouTube watch URL requires a valid 11-character v parameter");
    }
    videoId = vParam;
    const listParam = params.get("list");
    if (listParam !== undefined) {
      playlistId = validateYoutubePlaylistId(listParam);
    }
    const indexParam = params.get("index");
    if (indexParam !== undefined) {
      if (playlistId === undefined) {
        throw new Error("YouTube index parameter requires a list parameter");
      }
      parseBoundedIntString(indexParam, 1, 9_999, "index");
    }
    startSeconds = parseYoutubeStartTime(params);
  } else if (url.pathname === "/playlist") {
    const params = parseQueryParams(url, YOUTUBE_PLAYLIST_PARAMS);
    const listParam = params.get("list");
    if (listParam === undefined) {
      throw new Error("YouTube playlist URL requires a list parameter");
    }
    playlistId = validateYoutubePlaylistId(listParam);
  } else {
    const liveOrShorts = /^\/(?:live|shorts)\/([A-Za-z0-9_-]{11})\/?$/.exec(
      url.pathname,
    );
    if (liveOrShorts === null || liveOrShorts[1] === undefined) {
      throw new Error("Unsupported YouTube URL path");
    }
    videoId = liveOrShorts[1];
    const params = parseQueryParams(url, YOUTUBE_VIDEO_PARAMS);
    const listParam = params.get("list");
    if (listParam !== undefined) {
      playlistId = validateYoutubePlaylistId(listParam);
    }
    startSeconds = parseYoutubeStartTime(params);
  }

  if (videoId !== undefined) {
    const out = new URLSearchParams({
      autoplay: "1",
      mute: "1",
      loop: "1",
    });
    if (playlistId !== undefined) {
      out.set("list", playlistId);
    } else {
      out.set("playlist", videoId);
    }
    out.set("playsinline", "1");
    out.set("rel", "0");
    if (startSeconds > 0) {
      out.set("start", String(startSeconds));
    }
    return `https://www.youtube-nocookie.com/embed/${videoId}?${out.toString()}`;
  }

  if (playlistId !== undefined) {
    const out = new URLSearchParams({
      list: playlistId,
      autoplay: "1",
      mute: "1",
      loop: "1",
      playsinline: "1",
      rel: "0",
    });
    return `https://www.youtube-nocookie.com/embed/videoseries?${out.toString()}`;
  }

  throw new Error("Unable to extract YouTube video or playlist identifier");
}

function buildVimeoEmbed(url: URL): string {
  const host = assertAllowedHost(
    url,
    new Set(["vimeo.com", "www.vimeo.com", "player.vimeo.com"]),
    "vimeo",
  );

  let videoId: string | undefined;
  let queryTimeRaw: string | undefined;

  if (host === "player.vimeo.com") {
    const match = /^\/video\/([1-9][0-9]{0,11})\/?$/.exec(url.pathname);
    if (match === null || match[1] === undefined) {
      throw new Error("Invalid Vimeo player URL path");
    }
    videoId = match[1];
    const params = parseQueryParams(url, VIMEO_PLAYER_PARAMS);
    for (const key of [
      "autopause",
      "autoplay",
      "background",
      "byline",
      "controls",
      "dnt",
      "loop",
      "muted",
      "portrait",
      "title",
    ]) {
      assertParamInSet(params, key, FLAG_OR_BOOLEAN_VALUES);
    }
    queryTimeRaw = params.get("t");
  } else {
    const patterns = [
      /^\/([1-9][0-9]{0,11})\/?$/,
      /^\/video\/([1-9][0-9]{0,11})\/?$/,
      /^\/channels\/[A-Za-z0-9_-]{1,64}\/([1-9][0-9]{0,11})\/?$/,
      /^\/groups\/[A-Za-z0-9_-]{1,64}\/videos\/([1-9][0-9]{0,11})\/?$/,
    ];
    for (const pattern of patterns) {
      const match = pattern.exec(url.pathname);
      if (match !== null && match[1] !== undefined) {
        videoId = match[1];
        break;
      }
    }
    if (videoId === undefined) {
      throw new Error("Vimeo URL must reference a public numeric video ID");
    }
    const params = parseQueryParams(url, VIMEO_PAGE_PARAMS);
    queryTimeRaw = params.get("t");
  }

  let hashTimeRaw: string | undefined;
  if (url.hash !== "") {
    const hashMatch = /^#t=([0-9hmsHMS]{1,16})$/.exec(url.hash);
    if (hashMatch === null || hashMatch[1] === undefined) {
      throw new Error("Vimeo URL only allows a bounded #t= time fragment");
    }
    hashTimeRaw = hashMatch[1];
  }

  if (queryTimeRaw !== undefined && hashTimeRaw !== undefined) {
    throw new Error("Vimeo URL must not specify both query and fragment time");
  }

  const rawTime = queryTimeRaw ?? hashTimeRaw;
  const startSeconds =
    rawTime !== undefined ? parseBoundedDuration(rawTime) : 0;

  const base = `https://player.vimeo.com/video/${videoId}?autoplay=1&muted=1&loop=1&autopause=0&dnt=1`;
  return startSeconds > 0 ? `${base}#t=${startSeconds}s` : base;
}

function buildLookerEmbed(url: URL): string {
  assertAllowedHost(url, new Set(["lookerstudio.google.com"]), "looker");
  parseQueryParams(url, EMPTY_PARAMS);

  const match =
    /^\/(?:embed\/)?reporting\/([A-Za-z0-9-]{16,64})(?:\/page\/([A-Za-z0-9_-]{1,64}))?\/?$/.exec(
      url.pathname,
    );
  if (match === null || match[1] === undefined) {
    throw new Error("Looker Studio URL must be a public reporting link");
  }
  const reportId = match[1];
  const pageId = match[2];
  if (pageId !== undefined && pageId.toLowerCase() === "edit") {
    throw new Error("Looker Studio edit links are not allowed");
  }

  return pageId !== undefined
    ? `https://lookerstudio.google.com/embed/reporting/${reportId}/page/${pageId}`
    : `https://lookerstudio.google.com/embed/reporting/${reportId}`;
}

function buildTableauEmbed(url: URL): string {
  assertAllowedHost(url, new Set(["public.tableau.com"]), "tableau");
  const params = parseQueryParams(url, TABLEAU_ALLOWED_PARAMS);

  const embedVal = params.get(":embed");
  if (
    embedVal !== undefined &&
    embedVal !== "y" &&
    embedVal !== "yes" &&
    embedVal !== "true"
  ) {
    throw new Error("Invalid Tableau :embed parameter");
  }
  const showHomeVal = params.get(":showVizHome");
  if (
    showHomeVal !== undefined &&
    showHomeVal !== "no" &&
    showHomeVal !== "n" &&
    showHomeVal !== "false"
  ) {
    throw new Error("Invalid Tableau :showVizHome parameter");
  }
  const toolbarVal = params.get(":toolbar");
  if (
    toolbarVal !== undefined &&
    toolbarVal !== "yes" &&
    toolbarVal !== "no" &&
    toolbarVal !== "top" &&
    toolbarVal !== "bottom"
  ) {
    throw new Error("Invalid Tableau :toolbar parameter");
  }
  const tabsVal = params.get(":tabs");
  if (tabsVal !== undefined && tabsVal !== "yes" && tabsVal !== "no") {
    throw new Error("Invalid Tableau :tabs parameter");
  }
  const languageVal = params.get(":language");
  if (
    languageVal !== undefined &&
    !/^[a-z]{2}(?:-[A-Z]{2})?$/.test(languageVal)
  ) {
    throw new Error("Invalid Tableau :language parameter");
  }
  const publishVal = params.get("publish");
  if (publishVal !== undefined && publishVal !== "yes") {
    throw new Error("Invalid Tableau publish parameter");
  }

  const viewsMatch =
    /^\/views\/([A-Za-z0-9_.-]{1,128})\/([A-Za-z0-9_.-]{1,128})\/?$/.exec(
      url.pathname,
    );
  const profileMatch =
    /^\/app\/profile\/([A-Za-z0-9_.-]{1,128})\/viz\/([A-Za-z0-9_.-]{1,128})\/([A-Za-z0-9_.-]{1,128})\/?$/.exec(
      url.pathname,
    );

  let workbook: string | undefined;
  let sheet: string | undefined;

  if (viewsMatch !== null) {
    workbook = viewsMatch[1];
    sheet = viewsMatch[2];
  } else if (profileMatch !== null) {
    workbook = profileMatch[2];
    sheet = profileMatch[3];
  }

  if (
    workbook === undefined ||
    sheet === undefined ||
    workbook === "." ||
    workbook === ".." ||
    sheet === "." ||
    sheet === ".."
  ) {
    throw new Error(
      "Tableau URL must be a public.tableau.com /views/<workbook>/<sheet> or profile /viz/ link",
    );
  }

  const parts = [
    ":embed=y",
    ":showVizHome=no",
    `:toolbar=${toolbarVal ?? "no"}`,
  ];
  if (tabsVal !== undefined) {
    parts.push(`:tabs=${tabsVal}`);
  }
  if (languageVal !== undefined) {
    parts.push(`:language=${languageVal}`);
  }

  return `https://public.tableau.com/views/${workbook}/${sheet}?${parts.join("&")}`;
}

function buildPowerBiEmbed(url: URL): string {
  assertAllowedHost(url, new Set(["app.powerbi.com"]), "powerbi");
  if (url.pathname !== "/view" && url.pathname !== "/view/") {
    throw new Error("Power BI URL must be a public /view link");
  }

  const params = parseQueryParams(url, POWERBI_ALLOWED_PARAMS);
  const reportId = params.get("r");
  if (
    reportId === undefined ||
    !/^[A-Za-z0-9+/_-]{16,512}={0,2}$/.test(reportId)
  ) {
    throw new Error("Power BI public view requires a valid r identifier");
  }

  const out = new URLSearchParams({ r: reportId });

  const pageName = params.get("pageName");
  if (pageName !== undefined) {
    if (!/^[A-Za-z0-9_-]{1,128}$/.test(pageName)) {
      throw new Error("Invalid Power BI pageName parameter");
    }
    out.set("pageName", pageName);
  }

  const chromeless = assertParamInSet(
    params,
    "chromeless",
    FLAG_OR_BOOLEAN_VALUES,
  );
  if (chromeless !== undefined) {
    out.set("chromeless", chromeless);
  }

  const navPane = assertParamInSet(
    params,
    "navContentPaneEnabled",
    BOOLEAN_STRING_VALUES,
  );
  if (navPane !== undefined) {
    out.set("navContentPaneEnabled", navPane);
  }

  const filterPane = assertParamInSet(
    params,
    "filterPaneEnabled",
    BOOLEAN_STRING_VALUES,
  );
  if (filterPane !== undefined) {
    out.set("filterPaneEnabled", filterPane);
  }

  return `https://app.powerbi.com/view?${out.toString()}`;
}

function buildNotionEmbed(url: URL): string {
  const host = url.hostname.toLowerCase();
  const labels = host.split(".");
  if (labels.length !== 3 || labels[1] !== "notion" || labels[2] !== "site") {
    throw new Error("Notion URL must use a public <workspace>.notion.site host");
  }
  const workspace = labels[0];
  if (
    workspace === undefined ||
    !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(workspace) ||
    NOTION_RESERVED_WORKSPACES.has(workspace)
  ) {
    throw new Error("Invalid Notion workspace subdomain");
  }

  const match = /^\/((?:[A-Za-z0-9-]+-)?[0-9a-fA-F]{32})\/?$/.exec(
    url.pathname,
  );
  if (match === null || match[1] === undefined) {
    throw new Error("Notion URL must reference a public page with a 32-hex ID");
  }
  const pageSegment = match[1];

  const params = parseQueryParams(url, NOTION_ALLOWED_PARAMS);
  const pvs = params.get("pvs");
  if (pvs !== undefined && pvs !== "4") {
    throw new Error("Invalid Notion pvs parameter");
  }
  const viewId = params.get("v");
  if (viewId !== undefined && !/^[0-9a-fA-F]{32}$/.test(viewId)) {
    throw new Error("Invalid Notion view identifier");
  }

  return viewId !== undefined
    ? `https://${workspace}.notion.site/${pageSegment}?v=${viewId}`
    : `https://${workspace}.notion.site/${pageSegment}`;
}

function buildPosterMyWallEmbed(url: URL): string {
  assertAllowedHost(
    url,
    new Set(["www.postermywall.com", "postermywall.com"]),
    "postermywall",
  );
  parseQueryParams(url, EMPTY_PARAMS);

  const match =
    /^\/index\.php\/poster\/(?:view|embed)\/([A-Za-z0-9_-]{8,64})\/?$/.exec(
      url.pathname,
    );
  if (match === null || match[1] === undefined) {
    throw new Error(
      "PosterMyWall URL must be a public /index.php/poster/view/<id> link",
    );
  }

  return `https://www.postermywall.com/index.php/poster/view/${match[1]}`;
}

function buildAdobeEmbed(url: URL): string {
  const host = assertAllowedHost(
    url,
    new Set(["express.adobe.com", "new.express.adobe.com"]),
    "adobe",
  );
  parseQueryParams(url, EMPTY_PARAMS);

  if (host === "express.adobe.com") {
    const legacyMatch = /^\/(page|post|video)\/([A-Za-z0-9_-]{6,64})\/?$/.exec(
      url.pathname,
    );
    if (
      legacyMatch !== null &&
      legacyMatch[1] !== undefined &&
      legacyMatch[2] !== undefined
    ) {
      return `https://express.adobe.com/${legacyMatch[1]}/${legacyMatch[2]}/`;
    }
  }

  const publishedMatch =
    /^\/(published|publishedV2)\/(urn:aaid:sc:[A-Za-z0-9]{2,16}:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\/?$/.exec(
      url.pathname,
    );
  if (
    publishedMatch !== null &&
    publishedMatch[1] !== undefined &&
    publishedMatch[2] !== undefined
  ) {
    return `https://new.express.adobe.com/${publishedMatch[1]}/${publishedMatch[2]}`;
  }

  throw new Error("Adobe URL must be a public Adobe Express HTTPS web view");
}

function buildTrafficEmbed(url: URL): string {
  assertAllowedHost(url, new Set(["www.google.com"]), "traffic");
  if (url.pathname !== "/maps/embed") {
    throw new Error("Traffic URL must be an official /maps/embed URL");
  }

  const params = parseQueryParams(url, TRAFFIC_ALLOWED_PARAMS);
  const pb = params.get("pb");
  if (
    pb === undefined ||
    pb.length < 12 ||
    pb.length > MAX_PARAM_VALUE_LENGTH ||
    !/^!(?:[0-9]+[A-Za-z][^!]*)(?:![0-9]+[A-Za-z][^!]*)+$/.test(pb) ||
    /[\u0000-\u001F\u007F<>"`\\@]/.test(pb) ||
    /(?:https?:|javascript:|data:)/i.test(pb)
  ) {
    throw new Error("Traffic URL requires a valid Google Maps pb embed payload");
  }

  const hl = params.get("hl");
  if (hl !== undefined && !/^[a-z]{2}(?:-[A-Za-z]{2,4})?$/.test(hl)) {
    throw new Error("Invalid Google Maps hl language parameter");
  }

  const encodedPb = encodeURIComponent(pb);
  return hl !== undefined
    ? `https://www.google.com/maps/embed?pb=${encodedPb}&hl=${encodeURIComponent(hl)}`
    : `https://www.google.com/maps/embed?pb=${encodedPb}`;
}

function buildTikTokEmbed(url: URL): string {
  assertAllowedHost(
    url,
    new Set(["www.tiktok.com", "tiktok.com", "m.tiktok.com"]),
    "tiktok",
  );

  const userVideoMatch =
    /^\/@([A-Za-z0-9._]{2,24})\/video\/([0-9]{8,22})\/?$/.exec(url.pathname);
  if (
    userVideoMatch !== null &&
    userVideoMatch[1] !== undefined &&
    userVideoMatch[2] !== undefined
  ) {
    const username = userVideoMatch[1];
    if (
      username.startsWith(".") ||
      username.endsWith(".") ||
      username.includes("..")
    ) {
      throw new Error("Invalid TikTok username");
    }
    parseQueryParams(url, EMPTY_PARAMS);
    return `https://www.tiktok.com/player/v1/${userVideoMatch[2]}?autoplay=1&loop=1&rel=0`;
  }

  const playerMatch = /^\/player\/v1\/([0-9]{8,22})\/?$/.exec(url.pathname);
  if (playerMatch !== null && playerMatch[1] !== undefined) {
    const params = parseQueryParams(url, TIKTOK_PLAYER_PARAMS);
    for (const key of params.keys()) {
      assertParamInSet(params, key, BINARY_FLAG_VALUES);
    }
    return `https://www.tiktok.com/player/v1/${playerMatch[1]}?autoplay=1&loop=1&rel=0`;
  }

  const embedMatch = /^\/embed(?:\/v2)?\/([0-9]{8,22})\/?$/.exec(url.pathname);
  if (embedMatch !== null && embedMatch[1] !== undefined) {
    parseQueryParams(url, EMPTY_PARAMS);
    return `https://www.tiktok.com/player/v1/${embedMatch[1]}?autoplay=1&loop=1&rel=0`;
  }

  throw new Error("TikTok URL must reference an individual public video");
}

function buildInstagramEmbed(url: URL): string {
  assertAllowedHost(
    url,
    new Set(["www.instagram.com", "instagram.com"]),
    "instagram",
  );
  parseQueryParams(url, EMPTY_PARAMS);

  const match =
    /^\/(p|reel|reels)\/([A-Za-z0-9_-]{6,24})(?:\/embed(?:\/captioned)?)?\/?$/.exec(
      url.pathname,
    );
  if (match === null || match[1] === undefined || match[2] === undefined) {
    throw new Error("Instagram URL must reference an individual public post or reel");
  }

  const mediaType = match[1] === "reels" ? "reel" : match[1];
  return `https://www.instagram.com/${mediaType}/${match[2]}/embed/`;
}

function extractCanonicalFacebookPageUrl(pageUrl: URL): string {
  assertAllowedHost(
    pageUrl,
    new Set(["www.facebook.com", "facebook.com", "m.facebook.com"]),
    "facebook",
  );
  parseQueryParams(pageUrl, EMPTY_PARAMS);

  const pagesMatch =
    /^\/pages\/([A-Za-z0-9._-]{1,64})\/([0-9]{6,22})\/?$/.exec(
      pageUrl.pathname,
    );
  if (
    pagesMatch !== null &&
    pagesMatch[1] !== undefined &&
    pagesMatch[2] !== undefined &&
    pagesMatch[1] !== "." &&
    pagesMatch[1] !== ".."
  ) {
    return `https://www.facebook.com/pages/${pagesMatch[1]}/${pagesMatch[2]}`;
  }

  const slugMatch = /^\/([A-Za-z0-9.]{5,50})\/?$/.exec(pageUrl.pathname);
  if (slugMatch !== null && slugMatch[1] !== undefined) {
    const slug = slugMatch[1];
    if (
      !slug.startsWith(".") &&
      !slug.endsWith(".") &&
      !slug.includes("..") &&
      !FACEBOOK_RESERVED_SEGMENTS.has(slug.toLowerCase())
    ) {
      return `https://www.facebook.com/${slug}`;
    }
  }

  throw new Error("Facebook URL must reference a public Facebook page");
}

function buildFacebookEmbed(url: URL): string {
  assertAllowedHost(
    url,
    new Set(["www.facebook.com", "facebook.com", "m.facebook.com"]),
    "facebook",
  );

  let canonicalPageUrl: string;
  let tabs = "timeline";
  let adaptContainerWidth = "true";
  let hideCover = "false";
  let showFacepile = "false";
  let smallHeader: string | undefined;
  let width: number | undefined;
  let height: number | undefined;

  if (url.pathname === "/plugins/page.php") {
    const params = parseQueryParams(url, FACEBOOK_PLUGIN_PARAMS);
    const hrefRaw = params.get("href");
    if (hrefRaw === undefined) {
      throw new Error("Facebook Page Plugin URL requires an href parameter");
    }
    const innerUrl = parseSafeHttpsUrl(hrefRaw, false);
    canonicalPageUrl = extractCanonicalFacebookPageUrl(innerUrl);

    const tabsRaw = params.get("tabs");
    if (tabsRaw !== undefined) {
      const requestedTabs = tabsRaw.split(",");
      const seenTabs = new Set<string>();
      for (const tab of requestedTabs) {
        if ((tab !== "timeline" && tab !== "events") || seenTabs.has(tab)) {
          throw new Error("Invalid Facebook Page Plugin tabs parameter");
        }
        seenTabs.add(tab);
      }
      tabs = requestedTabs.join(",");
    }

    adaptContainerWidth =
      assertParamInSet(
        params,
        "adapt_container_width",
        BOOLEAN_STRING_VALUES,
      ) ?? "true";
    hideCover =
      assertParamInSet(params, "hide_cover", BOOLEAN_STRING_VALUES) ?? "false";
    showFacepile =
      assertParamInSet(params, "show_facepile", BOOLEAN_STRING_VALUES) ??
      "false";
    smallHeader = assertParamInSet(
      params,
      "small_header",
      BOOLEAN_STRING_VALUES,
    );

    const widthRaw = params.get("width");
    if (widthRaw !== undefined) {
      width = parseBoundedIntString(widthRaw, 180, 500, "width");
    }
    const heightRaw = params.get("height");
    if (heightRaw !== undefined) {
      height = parseBoundedIntString(heightRaw, 70, 1_200, "height");
    }
  } else {
    canonicalPageUrl = extractCanonicalFacebookPageUrl(url);
  }

  const out = new URLSearchParams({
    href: canonicalPageUrl,
    tabs,
    adapt_container_width: adaptContainerWidth,
    hide_cover: hideCover,
    show_facepile: showFacepile,
  });
  if (smallHeader !== undefined) {
    out.set("small_header", smallHeader);
  }
  if (width !== undefined) {
    out.set("width", String(width));
  }
  if (height !== undefined) {
    out.set("height", String(height));
  }

  return `https://www.facebook.com/plugins/page.php?${out.toString()}`;
}

function buildMondayEmbed(url: URL): string {
  assertAllowedHost(url, new Set(["share.monday.com"]), "monday");
  const params = parseQueryParams(url, MONDAY_ALLOWED_PARAMS);
  const region = assertParamInSet(params, "r", MONDAY_ALLOWED_REGIONS);

  const match = /^\/(?:boards|embed)\/([A-Za-z0-9_-]{12,64})\/?$/.exec(
    url.pathname,
  );
  if (match === null || match[1] === undefined) {
    throw new Error("Monday URL must be a public share.monday.com board link");
  }

  return region !== undefined
    ? `https://share.monday.com/boards/${match[1]}?r=${region}`
    : `https://share.monday.com/boards/${match[1]}`;
}

const BUILDERS: Readonly<Record<EmbedKind, EmbedBuilder>> = Object.freeze({
  canva: buildCanvaEmbed,
  slides: buildSlidesEmbed,
  youtube: buildYoutubeEmbed,
  vimeo: buildVimeoEmbed,
  looker: buildLookerEmbed,
  tableau: buildTableauEmbed,
  powerbi: buildPowerBiEmbed,
  notion: buildNotionEmbed,
  postermywall: buildPosterMyWallEmbed,
  adobe: buildAdobeEmbed,
  traffic: buildTrafficEmbed,
  tiktok: buildTikTokEmbed,
  instagram: buildInstagramEmbed,
  facebook: buildFacebookEmbed,
  monday: buildMondayEmbed,
});

function isEmbedKind(kind: string): kind is EmbedKind {
  return Object.prototype.hasOwnProperty.call(BUILDERS, kind);
}

const rawExamples: Record<EmbedKind, string> = {
  canva: "https://www.canva.com/design/DAGDemoDesign01/PublicViewShare01/view",
  slides:
    "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/pub?start=true&loop=true&delayms=5000",
  youtube: "https://www.youtube.com/watch?v=DemoVideo01",
  vimeo: "https://vimeo.com/123456789",
  looker:
    "https://lookerstudio.google.com/reporting/00000000-0000-4000-8000-000000000001/page/p_overview",
  tableau:
    "https://public.tableau.com/views/WhySignageDemoWorkbook/OverviewDashboard",
  powerbi: "https://app.powerbi.com/view?r=DemoPublicPowerBiReportView00001",
  notion:
    "https://whysignage-demo.notion.site/Digital-Signage-Board-0123456789abcdef0123456789abcdef",
  postermywall:
    "https://www.postermywall.com/index.php/poster/view/0123456789abcdef0123456789abcdef",
  adobe: "https://express.adobe.com/page/DemoSignagePage01/",
  traffic:
    "https://www.google.com/maps/embed?pb=!1m14!1m12!1m3!1d12000!2d9.1900!3d45.4642!2m3!1f0!2f0!3f0!3m2!1i1024!2i768!4f13.1!5m1!1e1",
  tiktok: "https://www.tiktok.com/@whysignage/video/7123456789012345678",
  instagram: "https://www.instagram.com/p/DemoPost001/",
  facebook: "https://www.facebook.com/WhySignageOfficial",
  monday:
    "https://share.monday.com/boards/0123456789abcdef0123456789abcdef",
};

export const examples: Record<string, string> = Object.freeze(rawExamples);

export function buildEmbed(kind: string, raw: string, seconds: number): string {
  if (typeof kind !== "string" || !isEmbedKind(kind)) {
    throw new Error(`Unsupported embed kind: ${String(kind)}`);
  }

  const validSeconds = validateSeconds(seconds);
  const parsed = parseSafeHttpsUrl(raw, kind === "vimeo");
  return BUILDERS[kind](parsed, validSeconds);
}
