export namespace main {
	
	export class Boot {
	    hasSession: boolean;
	    source: string;
	    notifications: boolean;
	    canNotify: boolean;
	    version: string;
	    layout: string;
	    hotkey: string;
	    canMenubar: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Boot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hasSession = source["hasSession"];
	        this.source = source["source"];
	        this.notifications = source["notifications"];
	        this.canNotify = source["canNotify"];
	        this.version = source["version"];
	        this.layout = source["layout"];
	        this.hotkey = source["hotkey"];
	        this.canMenubar = source["canMenubar"];
	    }
	}
	export class UILink {
	    url: string;
	    title?: string;
	    description?: string;
	    image?: string;
	    place?: string;
	
	    static createFrom(source: any = {}) {
	        return new UILink(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.image = source["image"];
	        this.place = source["place"];
	    }
	}
	export class UIFile {
	    kind: string;
	    name: string;
	    mime?: string;
	    size?: number;
	    url?: string;
	    preview?: string;
	    width?: number;
	    height?: number;
	    durationMs?: number;
	    waveform?: string;
	    failed?: boolean;
	    thumbhash?: string;
	    reaction?: string;
	    myReaction?: string;
	
	    static createFrom(source: any = {}) {
	        return new UIFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.mime = source["mime"];
	        this.size = source["size"];
	        this.url = source["url"];
	        this.preview = source["preview"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.durationMs = source["durationMs"];
	        this.waveform = source["waveform"];
	        this.failed = source["failed"];
	        this.thumbhash = source["thumbhash"];
	        this.reaction = source["reaction"];
	        this.myReaction = source["myReaction"];
	    }
	}
	export class UIMessage {
	    id: string;
	    kind: string;
	    who?: string;
	    content: string;
	    at: number;
	    clientId?: string;
	    files?: UIFile[];
	    readAt?: number;
	    reaction?: string;
	    myReaction?: string;
	    link?: UILink;
	    thread?: string;
	    threadId?: string;
	    queued?: boolean;
	    replies?: number;
	    replyTo?: string;
	    replyToId?: string;
	    detail?: string;
	    note?: string;
	    options?: string[];
	
	    static createFrom(source: any = {}) {
	        return new UIMessage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.who = source["who"];
	        this.content = source["content"];
	        this.at = source["at"];
	        this.clientId = source["clientId"];
	        this.files = this.convertValues(source["files"], UIFile);
	        this.readAt = source["readAt"];
	        this.reaction = source["reaction"];
	        this.myReaction = source["myReaction"];
	        this.link = this.convertValues(source["link"], UILink);
	        this.thread = source["thread"];
	        this.threadId = source["threadId"];
	        this.queued = source["queued"];
	        this.replies = source["replies"];
	        this.replyTo = source["replyTo"];
	        this.replyToId = source["replyToId"];
	        this.detail = source["detail"];
	        this.note = source["note"];
	        this.options = source["options"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Connected {
	    name: string;
	    source: string;
	    messages: UIMessage[];
	    hasOlder: boolean;
	    working: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Connected(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.source = source["source"];
	        this.messages = this.convertValues(source["messages"], UIMessage);
	        this.hasOlder = source["hasOlder"];
	        this.working = source["working"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Contact {
	    text?: string;
	    voice?: string;
	    email?: string;
	
	    static createFrom(source: any = {}) {
	        return new Contact(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.voice = source["voice"];
	        this.email = source["email"];
	    }
	}
	export class Older {
	    messages: UIMessage[];
	    hasOlder: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Older(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.messages = this.convertValues(source["messages"], UIMessage);
	        this.hasOlder = source["hasOlder"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OutgoingFile {
	    name: string;
	    mime: string;
	    data: string;
	    durationMs?: number;
	    poster?: string;
	    waveform?: string;
	
	    static createFrom(source: any = {}) {
	        return new OutgoingFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mime = source["mime"];
	        this.data = source["data"];
	        this.durationMs = source["durationMs"];
	        this.poster = source["poster"];
	        this.waveform = source["waveform"];
	    }
	}
	
	export class UIHostedFile {
	    id: string;
	    title: string;
	    url: string;
	    at: number;
	
	    static createFrom(source: any = {}) {
	        return new UIHostedFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.at = source["at"];
	    }
	}
	
	
	export class UITopic {
	    id: string;
	    title: string;
	    icon?: string;
	    preview?: string;
	    replies: number;
	    at: number;
	
	    static createFrom(source: any = {}) {
	        return new UITopic(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.icon = source["icon"];
	        this.preview = source["preview"];
	        this.replies = source["replies"];
	        this.at = source["at"];
	    }
	}

}

