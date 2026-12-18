// Unrestricted greedy query generation with one independent sequence per example.
#include "llama.h"
#include "nlohmann/json.hpp"
#include <algorithm>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>
using json=nlohmann::json;
static void check(bool ok, const char *message) {
    if(!ok) throw std::runtime_error(message);
}
int main(int argc,char **argv) try {
    check(argc==2,"decode model.gguf");
    constexpr int width=8,limit=20;
    llama_backend_init();
    auto mp=llama_model_default_params();
    mp.n_gpu_layers=999;
    auto model=llama_model_load_from_file(argv[1],mp);
    check(model,"model");
    auto vocab=llama_model_get_vocab(model);
    auto cp=llama_context_default_params();
    cp.n_ctx=256*width;
    cp.n_seq_max=width;
    cp.n_batch=cp.n_ubatch=128*width;
    cp.flash_attn_type=LLAMA_FLASH_ATTN_TYPE_DISABLED;
    auto ctx=llama_init_from_model(model,cp);
    check(ctx,"context");
    auto batch=llama_batch_init(128*width,0,1);
    for(;;){
        llama_memory_clear(llama_get_memory(ctx),true);
        batch.n_tokens=0;
        int pos[width]={},length[width]={},last[width]={};
        std::string keys[width],answer[width],line;
        std::vector<llama_token> tokens[width];
        auto append=[&](int i,llama_token id,bool output) {
            int j=batch.n_tokens++;
            batch.token[j]=id;
            batch.pos[j]=pos[i]++;
            batch.n_seq_id[j]=1;
            batch.seq_id[j][0]=i;
            batch.logits[j]=output;
            last[i]=j;
        };
        int n=0;
        for(;n<width && std::getline(std::cin,line);n++){
            auto row=json::parse(line);
            keys[n]=row.at(0);
            std::string text=row.at(1);
            llama_token input[128];
            length[n]=llama_tokenize(vocab,text.data(),text.size(),input,128,false,true);
            check(length[n]>0 && length[n]<=128,"input length");
            for(int k=0;k<length[n];k++)append(n,input[k],k+1==length[n]);
        }
        if(!n)break;
        for(int step=0;step<limit && batch.n_tokens;step++){
            check(llama_decode(ctx,batch)==0,"decode");
            batch.n_tokens=0;
            for(int i=0;i<n;i++){
                if(last[i]<0)continue;
                auto p=llama_get_logits_ith(ctx,last[i]);
                check(p,"logits");
                llama_token t=std::max_element(p,p+llama_vocab_n_tokens(vocab))-p;
                last[i]=-1;
                if(llama_vocab_is_eog(vocab,t))continue;
                char buf[1024];
                int m=llama_token_to_piece(vocab,t,buf,sizeof(buf),0,true);
                check(m>=0,"piece");
                answer[i].append(buf,m);
                tokens[i].push_back(t);
                append(i,t,true);
            }
        }
        for(int i=0;i<n;i++)std::cout<<json::array({keys[i],length[i],tokens[i],answer[i]})<<'\n';
        std::cout.flush();
    }
    llama_batch_free(batch);
    llama_free(ctx);
    llama_model_free(model);
    llama_backend_free();
    return 0;
} catch(const std::exception &e) {
    std::cerr<<e.what()<<std::endl;
    return 1;
}
