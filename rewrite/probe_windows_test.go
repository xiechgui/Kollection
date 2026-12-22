package main
import "testing"
func TestProbeParser(t *testing.T){
 v,err:=streamInfo([]byte(`{"streams":[{"width":7680,"height":3840,"avg_frame_rate":"0/0","r_frame_rate":"60000/1001","codec_name":"hevc","pix_fmt":"yuv420p10le"}],"format":{"duration":"90.1","bit_rate":"90000000"}}`))
 if err!=nil||v.Width!=7680||v.FPS<59.93||v.FPS>59.95||v.Mbps!=90||v.Seconds!=90.1{t.Fatal(v,err)}
 if _,e:=streamInfo([]byte(`{"streams":[]}`));e==nil{t.Fatal("missing video")}
}
