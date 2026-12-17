export namespace main {
	
	export class Boot {
	    hasSession: boolean;
	    source: string;
	    notifications: boolean;
	    canNotify: boolean;
	    version: string;
	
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
	    }
	}
	export class UIMessage {
	    id: string;
	    kind: string;
	    who?: string;
	    content: string;
	    at: number;
	    clientId?: string;
	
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

}

