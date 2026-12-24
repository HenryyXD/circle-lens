// The steps of render.Enlargement, on the graphics card. The colours stay in the order they come in.
cbuffer Job : register(b0) {
	int2 inSize, outSize; // textures are kept from one picture to the next, so they can be larger than it
	float sharpen;        // of 1
};
struct Tap { int4 at; float4 weight; };
StructuredBuffer<Tap> taps : register(t0); // the columns, then the rows
Texture2D<float4> source : register(t1);
Texture2D<float4> before : register(t2); // the step before
RWTexture2D<float4> result : register(u0);

[numthreads(8, 8, 1)] void across(uint3 id : SV_DispatchThreadID) {
	Tap tap = taps[id.x];
	result[id.xy] = source[int2(tap.at.x, id.y)] * tap.weight.x + source[int2(tap.at.y, id.y)] * tap.weight.y
		+ source[int2(tap.at.z, id.y)] * tap.weight.z + source[int2(tap.at.w, id.y)] * tap.weight.w;
}

// value, kept in the range of the four source pixels nearest to it.
float4 inRange(float4 value, int2 at) {
	int2 x = taps[at.x].at.yz, y = taps[outSize.x + at.y].at.yz;
	float4 a = source[int2(x.x, y.x)], b = source[int2(x.y, y.x)], c = source[int2(x.x, y.y)], d = source[int2(x.y, y.y)];
	return clamp(value, min(min(a, b), min(c, d)), max(max(a, b), max(c, d)));
}

[numthreads(8, 8, 1)] void down(uint3 id : SV_DispatchThreadID) {
	Tap tap = taps[outSize.x + id.y];
	result[id.xy] = inRange(before[int2(id.x, tap.at.x)] * tap.weight.x + before[int2(id.x, tap.at.y)] * tap.weight.y
		+ before[int2(id.x, tap.at.z)] * tap.weight.z + before[int2(id.x, tap.at.w)] * tap.weight.w, id.xy);
}

[numthreads(8, 8, 1)] void sharpened(uint3 id : SV_DispatchThreadID) {
	int2 p = id.xy, last = outSize - 1;
	float4 v = before[p];
	float4 around = before[int2(p.x, max(p.y - 1, 0))] + before[int2(p.x, min(p.y + 1, last.y))]
		+ before[int2(max(p.x - 1, 0), p.y)] + before[int2(min(p.x + 1, last.x), p.y)];
	result[p] = inRange(v + (4 * v - around) * sharpen, p);
}
