RWBuffer<float4> result : register(u0);
[numthreads(64, 1, 1)]
void main(uint3 id : SV_DispatchThreadID) {
 float4 x = frac((float)id.x * float4(0.1341, 0.2743, 0.4191, 0.7113));
 [unroll] for(int i=0; i<96; ++i) {
   x = frac(x.yzwx * x.wxyz + x * 1.13579 + 0.127);
 }
 result[id.x] = x;
}
