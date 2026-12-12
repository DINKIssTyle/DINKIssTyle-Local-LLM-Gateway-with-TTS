export namespace core {
	
	export class BrowserAssetStatus {
	    supported: boolean;
	    installed: boolean;
	    downloading: boolean;
	    installing: boolean;
	    version: string;
	    executablePath: string;
	    installDir: string;
	    message: string;
	    diskBytes?: number;
	    estimatedBytes?: number;
	    runtimeState?: string;
	    canUninstall: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BrowserAssetStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.supported = source["supported"];
	        this.installed = source["installed"];
	        this.downloading = source["downloading"];
	        this.installing = source["installing"];
	        this.version = source["version"];
	        this.executablePath = source["executablePath"];
	        this.installDir = source["installDir"];
	        this.message = source["message"];
	        this.diskBytes = source["diskBytes"];
	        this.estimatedBytes = source["estimatedBytes"];
	        this.runtimeState = source["runtimeState"];
	        this.canUninstall = source["canUninstall"];
	    }
	}
	export class DebugTraceEntry {
	    id: number;
	    timestamp: string;
	    source: string;
	    stage: string;
	    message: string;
	    details?: Record<string, string>;
	    payload?: string;
	
	    static createFrom(source: any = {}) {
	        return new DebugTraceEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.source = source["source"];
	        this.stage = source["stage"];
	        this.message = source["message"];
	        this.details = source["details"];
	        this.payload = source["payload"];
	    }
	}
	export class EmbeddingModelConfig {
	    provider: string;
	    modelId: string;
	    enabled: boolean;
	    useJevDecisions: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EmbeddingModelConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.modelId = source["modelId"];
	        this.enabled = source["enabled"];
	        this.useJevDecisions = source["useJevDecisions"];
	    }
	}
	export class HealthCheckResult {
	    llmStatus: string;
	    llmMessage: string;
	    ttsStatus: string;
	    ttsMessage: string;
	    serverModel: string;
	
	    static createFrom(source: any = {}) {
	        return new HealthCheckResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.llmStatus = source["llmStatus"];
	        this.llmMessage = source["llmMessage"];
	        this.ttsStatus = source["ttsStatus"];
	        this.ttsMessage = source["ttsMessage"];
	        this.serverModel = source["serverModel"];
	    }
	}
	export class HuggingFaceTokenStatus {
	    configured: boolean;
	    source: string;
	    masked?: string;
	
	    static createFrom(source: any = {}) {
	        return new HuggingFaceTokenStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configured = source["configured"];
	        this.source = source["source"];
	        this.masked = source["masked"];
	    }
	}
	export class LLMConnection {
	    id: string;
	    name: string;
	    endpoint: string;
	    mode: string;
	    manage_models: boolean;
	    api_key?: string;
	    has_api_key?: boolean;
	    api_key_length?: number;
	
	    static createFrom(source: any = {}) {
	        return new LLMConnection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.endpoint = source["endpoint"];
	        this.mode = source["mode"];
	        this.manage_models = source["manage_models"];
	        this.api_key = source["api_key"];
	        this.has_api_key = source["has_api_key"];
	        this.api_key_length = source["api_key_length"];
	    }
	}
	export class LLMConnectionUpdate {
	    id: string;
	    name: string;
	    endpoint: string;
	    mode: string;
	    manage_models: boolean;
	    api_key?: string;
	
	    static createFrom(source: any = {}) {
	        return new LLMConnectionUpdate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.endpoint = source["endpoint"];
	        this.mode = source["mode"];
	        this.manage_models = source["manage_models"];
	        this.api_key = source["api_key"];
	    }
	}
	export class ManagedModelDownloadState {
	    key: string;
	    kind: string;
	    modelId: string;
	    displayName: string;
	    active: boolean;
	    finished: boolean;
	    success: boolean;
	    status: string;
	    message: string;
	    currentFile: string;
	    filesCompleted: number;
	    filesTotal: number;
	    bytesDownloaded: number;
	    bytesTotal: number;
	    progressPct: number;
	
	    static createFrom(source: any = {}) {
	        return new ManagedModelDownloadState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.kind = source["kind"];
	        this.modelId = source["modelId"];
	        this.displayName = source["displayName"];
	        this.active = source["active"];
	        this.finished = source["finished"];
	        this.success = source["success"];
	        this.status = source["status"];
	        this.message = source["message"];
	        this.currentFile = source["currentFile"];
	        this.filesCompleted = source["filesCompleted"];
	        this.filesTotal = source["filesTotal"];
	        this.bytesDownloaded = source["bytesDownloaded"];
	        this.bytesTotal = source["bytesTotal"];
	        this.progressPct = source["progressPct"];
	    }
	}
	export class ManagedModelStatus {
	    key: string;
	    kind: string;
	    displayName: string;
	    provider: string;
	    modelId: string;
	    backend?: string;
	    installed: boolean;
	    active: boolean;
	    status: string;
	    runtimeState?: string;
	    message: string;
	    installDir: string;
	    downloadUrl?: string;
	    diskBytes?: number;
	    estimatedBytes?: number;
	    canDownload: boolean;
	    canUninstall: boolean;
	    canUpdate: boolean;
	    downloading: boolean;
	    currentFile?: string;
	    progressPct?: number;
	    progressText?: string;
	
	    static createFrom(source: any = {}) {
	        return new ManagedModelStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.kind = source["kind"];
	        this.displayName = source["displayName"];
	        this.provider = source["provider"];
	        this.modelId = source["modelId"];
	        this.backend = source["backend"];
	        this.installed = source["installed"];
	        this.active = source["active"];
	        this.status = source["status"];
	        this.runtimeState = source["runtimeState"];
	        this.message = source["message"];
	        this.installDir = source["installDir"];
	        this.downloadUrl = source["downloadUrl"];
	        this.diskBytes = source["diskBytes"];
	        this.estimatedBytes = source["estimatedBytes"];
	        this.canDownload = source["canDownload"];
	        this.canUninstall = source["canUninstall"];
	        this.canUpdate = source["canUpdate"];
	        this.downloading = source["downloading"];
	        this.currentFile = source["currentFile"];
	        this.progressPct = source["progressPct"];
	        this.progressText = source["progressText"];
	    }
	}
	export class OpenClawStatus {
	    enabled: boolean;
	    model: string;
	    has_token: boolean;
	    endpoint: string;
	    custom_endpoint: string;
	
	    static createFrom(source: any = {}) {
	        return new OpenClawStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.model = source["model"];
	        this.has_token = source["has_token"];
	        this.endpoint = source["endpoint"];
	        this.custom_endpoint = source["custom_endpoint"];
	    }
	}
	export class PushStatusInfo {
	    subscription_count: number;
	    vapid_public_key: string;
	
	    static createFrom(source: any = {}) {
	        return new PushStatusInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.subscription_count = source["subscription_count"];
	        this.vapid_public_key = source["vapid_public_key"];
	    }
	}
	export class ServerTTSConfig {
	    engine: string;
	    voiceStyle: string;
	    speed: number;
	    threads: number;
	    libraVoice?: string;
	    libraStyle?: string;
	    libraPace?: string;
	    phononVoice?: string;
	    phononDevice?: string;
	    osVoiceURI?: string;
	    osVoiceName?: string;
	    osVoiceLang?: string;
	    osRate?: number;
	    osPitch?: number;
	
	    static createFrom(source: any = {}) {
	        return new ServerTTSConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.engine = source["engine"];
	        this.voiceStyle = source["voiceStyle"];
	        this.speed = source["speed"];
	        this.threads = source["threads"];
	        this.libraVoice = source["libraVoice"];
	        this.libraStyle = source["libraStyle"];
	        this.libraPace = source["libraPace"];
	        this.phononVoice = source["phononVoice"];
	        this.phononDevice = source["phononDevice"];
	        this.osVoiceURI = source["osVoiceURI"];
	        this.osVoiceName = source["osVoiceName"];
	        this.osVoiceLang = source["osVoiceLang"];
	        this.osRate = source["osRate"];
	        this.osPitch = source["osPitch"];
	    }
	}
	export class WelcomeState {
	    showModal: boolean;
	    requiresMigration: boolean;
	    migrationMessage: string;
	    requiresTtsDownload: boolean;
	    ttsDownloadMessage: string;
	    canSkipTtsDownload: boolean;
	    restartRecommended: boolean;
	    primaryMessage: string;
	    secondaryMessage: string;
	
	    static createFrom(source: any = {}) {
	        return new WelcomeState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.showModal = source["showModal"];
	        this.requiresMigration = source["requiresMigration"];
	        this.migrationMessage = source["migrationMessage"];
	        this.requiresTtsDownload = source["requiresTtsDownload"];
	        this.ttsDownloadMessage = source["ttsDownloadMessage"];
	        this.canSkipTtsDownload = source["canSkipTtsDownload"];
	        this.restartRecommended = source["restartRecommended"];
	        this.primaryMessage = source["primaryMessage"];
	        this.secondaryMessage = source["secondaryMessage"];
	    }
	}

}

export namespace evenwebgateway {
	
	export class Config {
	    enabled: boolean;
	    baseUrl: string;
	    apiKey?: string;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.baseUrl = source["baseUrl"];
	        this.apiKey = source["apiKey"];
	    }
	}
	export class HealthStatus {
	    ok: boolean;
	    name: string;
	    version: string;
	    siteCount: number;
	
	    static createFrom(source: any = {}) {
	        return new HealthStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.siteCount = source["siteCount"];
	    }
	}

}

export namespace googleintegration {
	
	export class Settings {
	    client_id: string;
	    client_secret?: string;
	    services: string[];
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.client_id = source["client_id"];
	        this.client_secret = source["client_secret"];
	        this.services = source["services"];
	    }
	}
	export class Status {
	    client_id: string;
	    has_client_secret: boolean;
	    client_secret_length?: number;
	    services: string[];
	    authorized_services: string[];
	    connected: boolean;
	    email: string;
	    pending: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.client_id = source["client_id"];
	        this.has_client_secret = source["has_client_secret"];
	        this.client_secret_length = source["client_secret_length"];
	        this.services = source["services"];
	        this.authorized_services = source["authorized_services"];
	        this.connected = source["connected"];
	        this.email = source["email"];
	        this.pending = source["pending"];
	        this.message = source["message"];
	    }
	}

}

export namespace mcp {
	
	export class LLMIncident {
	    id: number;
	    model_id: string;
	    model_family: string;
	    llm_mode: string;
	    scope: string;
	    failure_kind: string;
	    recovery_strategy: string;
	    recovered: boolean;
	    http_status?: number;
	    error_detail?: string;
	    raw_snippet?: string;
	    elapsed_ms?: number;
	    created_at: string;
	
	    static createFrom(source: any = {}) {
	        return new LLMIncident(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.model_id = source["model_id"];
	        this.model_family = source["model_family"];
	        this.llm_mode = source["llm_mode"];
	        this.scope = source["scope"];
	        this.failure_kind = source["failure_kind"];
	        this.recovery_strategy = source["recovery_strategy"];
	        this.recovered = source["recovered"];
	        this.http_status = source["http_status"];
	        this.error_detail = source["error_detail"];
	        this.raw_snippet = source["raw_snippet"];
	        this.elapsed_ms = source["elapsed_ms"];
	        this.created_at = source["created_at"];
	    }
	}
	export class MemoryRetentionConfig {
	    coreDays: number;
	    workingDays: number;
	    ephemeralDays: number;
	
	    static createFrom(source: any = {}) {
	        return new MemoryRetentionConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.coreDays = source["coreDays"];
	        this.workingDays = source["workingDays"];
	        this.ephemeralDays = source["ephemeralDays"];
	    }
	}
	export class ModelFailureStat {
	    model_id: string;
	    model_family: string;
	    llm_mode: string;
	    scope: string;
	    failure_kind: string;
	    total_count: number;
	    recovered_count: number;
	    last_seen_at: string;
	
	    static createFrom(source: any = {}) {
	        return new ModelFailureStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model_id = source["model_id"];
	        this.model_family = source["model_family"];
	        this.llm_mode = source["llm_mode"];
	        this.scope = source["scope"];
	        this.failure_kind = source["failure_kind"];
	        this.total_count = source["total_count"];
	        this.recovered_count = source["recovered_count"];
	        this.last_seen_at = source["last_seen_at"];
	    }
	}

}

export namespace promptkit {
	
	export class SystemPrompt {
	    title: string;
	    prompt: string;
	
	    static createFrom(source: any = {}) {
	        return new SystemPrompt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.prompt = source["prompt"];
	    }
	}

}

export namespace scheduler {
	
	export class CreateRequest {
	    title: string;
	    prompt: string;
	    mode?: string;
	    model_id?: string;
	    enabled?: boolean;
	    timezone?: string;
	    run_at?: string;
	    delay_minutes?: number;
	    delay_seconds?: number;
	    repeat_type?: string;
	    repeat_interval?: number;
	    repeat_weekdays?: number[];
	    start_date?: string;
	    end_date?: string;
	    created_by?: string;
	
	    static createFrom(source: any = {}) {
	        return new CreateRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.prompt = source["prompt"];
	        this.mode = source["mode"];
	        this.model_id = source["model_id"];
	        this.enabled = source["enabled"];
	        this.timezone = source["timezone"];
	        this.run_at = source["run_at"];
	        this.delay_minutes = source["delay_minutes"];
	        this.delay_seconds = source["delay_seconds"];
	        this.repeat_type = source["repeat_type"];
	        this.repeat_interval = source["repeat_interval"];
	        this.repeat_weekdays = source["repeat_weekdays"];
	        this.start_date = source["start_date"];
	        this.end_date = source["end_date"];
	        this.created_by = source["created_by"];
	    }
	}
	export class Timer {
	    id: string;
	    user_id: string;
	    title: string;
	    prompt: string;
	    mode: string;
	    model_id?: string;
	    enabled: boolean;
	    timezone?: string;
	    run_at: string;
	    next_run_at: string;
	    repeat_type: string;
	    repeat_interval: number;
	    repeat_weekdays?: number[];
	    start_date?: string;
	    end_date?: string;
	    last_run_at?: string;
	    last_status?: string;
	    last_error?: string;
	    created_by?: string;
	    created_at: string;
	    updated_at: string;
	
	    static createFrom(source: any = {}) {
	        return new Timer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.user_id = source["user_id"];
	        this.title = source["title"];
	        this.prompt = source["prompt"];
	        this.mode = source["mode"];
	        this.model_id = source["model_id"];
	        this.enabled = source["enabled"];
	        this.timezone = source["timezone"];
	        this.run_at = source["run_at"];
	        this.next_run_at = source["next_run_at"];
	        this.repeat_type = source["repeat_type"];
	        this.repeat_interval = source["repeat_interval"];
	        this.repeat_weekdays = source["repeat_weekdays"];
	        this.start_date = source["start_date"];
	        this.end_date = source["end_date"];
	        this.last_run_at = source["last_run_at"];
	        this.last_status = source["last_status"];
	        this.last_error = source["last_error"];
	        this.created_by = source["created_by"];
	        this.created_at = source["created_at"];
	        this.updated_at = source["updated_at"];
	    }
	}
	export class UpdateRequest {
	    title?: string;
	    prompt?: string;
	    mode?: string;
	    model_id?: string;
	    enabled?: boolean;
	    timezone?: string;
	    run_at?: string;
	    delay_minutes?: number;
	    delay_seconds?: number;
	    repeat_type?: string;
	    repeat_interval?: number;
	    repeat_weekdays?: number[];
	    start_date?: string;
	    end_date?: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.prompt = source["prompt"];
	        this.mode = source["mode"];
	        this.model_id = source["model_id"];
	        this.enabled = source["enabled"];
	        this.timezone = source["timezone"];
	        this.run_at = source["run_at"];
	        this.delay_minutes = source["delay_minutes"];
	        this.delay_seconds = source["delay_seconds"];
	        this.repeat_type = source["repeat_type"];
	        this.repeat_interval = source["repeat_interval"];
	        this.repeat_weekdays = source["repeat_weekdays"];
	        this.start_date = source["start_date"];
	        this.end_date = source["end_date"];
	    }
	}

}

