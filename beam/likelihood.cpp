// Score exact answers under the frozen model. No answer labels or record IDs.
#include "llama.h"
#include "nlohmann/json.hpp"
#include <algorithm>
#include <cmath>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>
using json=nlohmann::json;
static void check(bool ok,const char *why) { if(!ok) throw std::runtime_error(why); }

int main(int argc,char **argv) try {
    check(argc==2,"likelihood model.gguf");
    llama_backend_init();
    auto mp=llama_model_default_params();
    mp.n_gpu_layers=999;
    auto model=llama_model_load_from_file(argv[1],mp);
    check(model,"model");
    auto vocab=llama_model_get_vocab(model);
    auto encode=[&](const std::string &s){
        std::vector<llama_token> ids(s.size()+8);
        int n=llama_tokenize(vocab,s.data(),s.size(),ids.data(),ids.size(),false,true);
        check(n>0&&n<=128,"token count");
        ids.resize(n);
        return ids;
    };
    auto end=encode("<|im_end|>");
    check(end.size()==1&&llama_vocab_is_eog(vocab,end[0]),"end marker");
    auto cp=llama_context_default_params();
    cp.n_ctx=256*8;
    cp.n_seq_max=8;
    cp.n_batch=cp.n_ubatch=128*8;
    cp.flash_attn_type=LLAMA_FLASH_ATTN_TYPE_DISABLED;
    auto ctx=llama_init_from_model(model,cp);
    check(ctx,"context");
    auto batch=llama_batch_init(128*8,0,1);
    std::string line;
    while(std::getline(std::cin,line)){
        const auto row=json::parse(line);
        const auto question=encode(row.at(1));
        const auto names=row.at(2).get<std::vector<std::string>>();
        check(names.size()==16,"menu length");
        json scores=json::array();
        for(int offset:{0,8}){
            llama_memory_clear(llama_get_memory(ctx),true);
            batch.n_tokens=0;
            std::vector<std::pair<int,llama_token>> targets[8];
            for(int i=0;i<8;i++){
                auto word=encode(names[offset+i]);
                auto sequence=question;
                sequence.insert(sequence.end(),word.begin(),word.end());
                check(sequence.size()<=128,"sequence length");
                for(size_t k=0;k<sequence.size();k++){
                    int t=batch.n_tokens++;
                    batch.token[t]=sequence[k];
                    batch.pos[t]=k;
                    batch.n_seq_id[t]=1;
                    batch.seq_id[t][0]=i;
                    batch.logits[t]=k+1>=question.size();
                    if(batch.logits[t])targets[i].push_back({t,k+1==sequence.size()?end[0]:sequence[k+1]});
                }
            }
            check(llama_decode(ctx,batch)==0,"decode");
            for(const auto &positions:targets){
                double score=0;
                for(auto [t,token]:positions){
                    auto p=llama_get_logits_ith(ctx,t);
                    check(p,"logits");
                    int size=llama_vocab_n_tokens(vocab);
                    double best=*std::max_element(p,p+size),sum=0;
                    for(int j=0;j<size;j++)sum+=std::exp(p[j]-best);
                    score+=p[token]-best-std::log(sum);
                }
                check(std::isfinite(score)&&score<=0,"log probability");
                scores.push_back(score);
            }
        }
        std::cout<<json::array({row.at(0),scores})<<std::endl;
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
