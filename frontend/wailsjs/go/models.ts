export namespace main {
	
	export class ShapeRect {
	    x: number;
	    y: number;
	    w: number;
	    h: number;
	    r: number;
	
	    static createFrom(source: any = {}) {
	        return new ShapeRect(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.x = source["x"];
	        this.y = source["y"];
	        this.w = source["w"];
	        this.h = source["h"];
	        this.r = source["r"];
	    }
	}

}

