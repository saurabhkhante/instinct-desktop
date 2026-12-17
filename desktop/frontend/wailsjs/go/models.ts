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
	
	    static createFrom(source: any = {}) {
	        return new Connected(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.source = source["source"];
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
	
	    static createFrom(source: any = {}) {
	        return new OutgoingFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mime = source["mime"];
	        this.data = source["data"];
	    }
	}
	

}

