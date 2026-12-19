// Independent forward simulator. No trace, production runtime or JS input.
// stdin: four native int32 priority tables, followed by SHAKE streams.
// stdout: the sequence of one-byte decisions and rewards to compare in Python.
#include <algorithm>
#include <array>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <tuple>
#include <vector>
using namespace std;

constexpr int ticks=10064;
int32_t risk[72], brief[72], pooled[18], lifetime[192];
unsigned char entropy[4096+ticks*128], output[ticks*8];
int position, role[8][4], strength[ticks][8];

uint32_t word(int offset){
    const auto *p=entropy+offset;
    return (uint32_t(p[0])<<24)|(uint32_t(p[1])<<16)|(uint32_t(p[2])<<8)|p[3];
}
int uniform(int n){
    uint32_t x;
    do{
        if(position>=4096)abort();
        x=word(position);
        position+=4;
    }while(x>=((1ULL<<32)/n)*n);
    return x%n;
}
void prepare(){
    position=0;
    for(auto &team:role){
        vector<int> pool={0,1,2,3};
        for(int &s:team){
            int k=uniform(int(pool.size()));
            s=pool[k];
            pool.erase(pool.begin()+k);
        }
    }
    int first=80+uniform(24);
    array<int,16> times{};
    for(int i=1;i<16;i++)times[i]=uniform(ticks-first-4096+1);
    sort(times.begin(),times.end());
    for(auto &row:strength)fill(row,row+8,0);
    for(int j=0;j<16;j++){
        int t=first+256*j+times[j],a=uniform(8);
        int b=(a+uniform(7)+1)%8;
        for(int d:{a,b}){
            int dir=strength[t][d]? -1:1;
            for(int r=t;r<ticks;r++)strength[r][d]+=dir*min(16,r-t+1);
        }
    }
}

struct Slot {
    unsigned char bits=0;
    int seen=0,hits=0,stamp=0;
    bool peak=false;
    int wins()const{return __builtin_popcount(unsigned(bits));}
    int band(int a,int b,int c)const{
        int top=(hits+2)*100,divisor=seen+4;
        return (top>=a*divisor)+(top>=b*divisor)+(top>=c*divisor);
    }
};
struct Topic {
    Slot s[4];
    int loss=0, alarm=0, left=0, earliest=0, last=-1;
    int leader()const{
        int a=0;
        for(int j=1;j<4;j++)if(s[j].wins()>s[a].wins())a=j;
        return a;
    }
    int rival(int a)const{
        int b=(a==0);
        for(int i=0;i<4;i++)if(i!=a&&s[i].stamp<s[b].stamp)b=i;
        return b;
    }
};
enum Policy {Alarm,Periodic,Oldest,Pooled,Short,Long};
int value(Policy policy,int t,const Slot &a,const Slot &b){
    int w=a.wins(),v=b.wins(),age=t-b.stamp;
    if(policy==Oldest)return 1;
    if(policy==Long){
        int index=a.band(62,71,82)*4+b.band(46,65,75);
        index=index*2+(b.seen>=64);
        index=index*2+(w>=6);
        return lifetime[index*3+(age>=128)+(age>=512)];
    }
    // The first two leader bins contain wins 0..4 and 5..6.
    int group=2*(3*((w>4)+(w>6))+(v>2)+(v>4))+b.peak;
    if(policy==Pooled)return pooled[group];
    return brief[group*4+(age>=128)+(age>=256)+(age>=512)];
}
void simulate(int world,Policy policy){
    Topic state[8];
    int slot=-1,left=0;
    for(int t=0;t<ticks;t++){
        int pick[8],probe=-1;
        for(int d=0;d<8;d++)pick[d]=t<64?t%4:state[d].leader();
        if(t>=64&&t<160){
            pair<int,int> top={-1,0};
            for(int d=0;d<8;d++){
                auto &x=state[d];
                auto &a=x.s[pick[d]];
                auto &b=x.s[x.rival(pick[d])];
                int w=a.wins(),gap=w-b.wins();
                int delta=2*__builtin_popcount(a.bits&15)-w;
                int id=18*clamp(w-4,0,3)+6*((gap>=2)+(gap>=4))+3*(t-b.stamp>=24)+(delta>=0)+(delta>0);
                pair<int,int> candidate={t%4?risk[id]:0,-x.last};
                if(candidate>top){probe=d;top=candidate;}
            }
        }else if(t>=160){
            for(int d=0;d<8;d++)if(state[d].left&&(probe<0||state[d].alarm<state[probe].alarm))probe=d;
            if(probe>=0){slot=-1;left=0;}
            else if(policy==Periodic&&(t-160)%64==0){
                probe=0;
                for(int d=1;d<8;d++)if(state[d].last<state[probe].last)probe=d;
            }else if(policy>=Oldest){
                if(!left&&(t-160)%(policy==Oldest?64:8)==0){
                    pair<int,int> top={0,0};
                    for(int d=0;d<8;d++)if(state[d].earliest<=t){
                        auto &s=state[d].s;
                        for(int j=0;j<4;j++)if(j!=pick[d]&&s[j].stamp<=t-32){
                            int v=value(policy,t,s[pick[d]],s[j]);
                            pair<int,int> candidate={v,t-s[j].stamp};
                            if(v>0&&candidate>top){slot=d*4+j;left=8;top=candidate;}
                        }
                    }
                }
                if(left)probe=slot/4;
            }
        }
        if(probe>=0){
            state[probe].last=t;
            pick[probe]=left?slot%4:state[probe].rival(pick[probe]);
        }
        for(int d=0;d<8;d++){
            int j=pick[d],r=role[d][j],level=strength[t][d];
            int base[]={78,55,58,38};
            if(!world)level=0;
            if(world!=2&&level!=0&&level!=16){
                level=level>strength[t-1][d]?16:0;
            }
            int rate=base[r]*16;
            if(r==0&&world!=3)rate-=38*level;
            if(r==3)rate+=56*level;
            int h=uint64_t(word(4096+128*t+16*d+4*j))*1600<(uint64_t(rate)<<32);
            output[t*8+d]=j+4*h+8*(probe==d);
            auto &x=state[d];auto &s=x.s[j];
            s.bits=2*s.bits+h;s.stamp=t;s.seen++;s.hits+=h;s.peak|=s.wins()>=7;
            if(t<160)continue;
            if(d==probe){
                if(left){
                    if(--left==0||!h||x.leader()==j){slot=-1;left=0;}
                }else if(x.left&&--x.left==0)x.earliest=t+65;
            }else if(!x.left&&t>=x.earliest){
                x.loss=max(0,x.loss+(h?-2:3));
                if(x.loss>=18){x.alarm=t+1;x.left=12;x.loss=0;}
            }
        }
    }
    if(fwrite(output,1,sizeof output,stdout)!=sizeof output)abort();
}
int main(int argc,char**){
    for(auto table:{pair{risk,72},pair{brief,72},pair{pooled,18},pair{lifetime,192}})
        if(fread(table.first,4,table.second,stdin)!=size_t(table.second))return 1;
    while(fread(entropy,1,sizeof entropy,stdin)==sizeof entropy){
        prepare();
        for(int w=0;w<4;w++){
            for(auto policy:{Alarm,Periodic,Oldest})simulate(w,policy);
            simulate(w,argc>1?Short:Pooled);
            simulate(w,argc>1?Long:Short);
        }
        fflush(stdout);
    }
}
