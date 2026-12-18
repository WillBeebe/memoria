// Independent first-token logits for Qwen3, one isolated sequence per input.
#include "llama.h"
#include "nlohmann/json.hpp"
#include <algorithm>
#include <cmath>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>

using json=nlohmann::json;
static void check(bool ok, const char *s) { if(!ok) throw std::runtime_error(s); }

int main(int argc,char **argv) try {
    check(argc==3,"prefill model.gguf batch_width");
    const int width=std::stoi(argv[2]);
    check(width>0 && width<=16,"invalid width");
    llama_backend_init();
    auto mp=llama_model_default_params();
    mp.n_gpu_layers=999;
    auto model=llama_model_load_from_file(argv[1],mp);
    check(model,"model load");
    const auto *vocab=llama_model_get_vocab(model);
    auto cp=llama_context_default_params();
    cp.n_ctx=256*width;
    cp.n_seq_max=width;
    cp.n_batch=cp.n_ubatch=256*width;
    cp.flash_attn_type=LLAMA_FLASH_ATTN_TYPE_DISABLED;
    auto ctx=llama_init_from_model(model,cp);
    check(ctx,"context");
    auto encode=[&](const std::string &s){
        std::vector<llama_token> ids(s.size()+8);
        int n=llama_tokenize(vocab,s.data(),s.size(),ids.data(),ids.size(),false,true);
        check(n>0 && n<=256,"unexpected token count");
        ids.resize(n);
        return ids;
    };
    const std::string symbols="ABCDEFGHIJKLMNOPQRXYZ";
    std::vector<llama_token> choices;
    for (auto c:symbols) {
        auto ids=encode(std::string(1,c));
        check(ids.size()==1,"letter token");
        choices.push_back(ids[0]);
    }
    auto batch=llama_batch_init(256*width,0,1);
    for (;;) {
        llama_memory_clear(llama_get_memory(ctx),true);
        batch.n_tokens=0;
        std::vector<std::string> keys;
        std::vector<int> ends;
        std::vector<size_t> offsets, sizes;
        std::string line;
        for (int i=0; i<width && std::getline(std::cin,line);i++) {
            auto row=json::parse(line);
            const auto alphabet=row.size()==2?std::string("ABC"):row.at(2).get<std::string>();
            check(alphabet=="ABCDEFGHIJKLMNOP" || alphabet=="AB" || alphabet=="ABC" || alphabet=="PQR" || alphabet=="XYZ","unknown alphabet");
            offsets.push_back(symbols.find(alphabet));
            sizes.push_back(alphabet.size());
            auto tokens=encode(row.at(1));
            keys.push_back(row.at(0));
            int pos=0;
            for (auto token:tokens) {
                int j=batch.n_tokens++;
                batch.token[j]=token;
                batch.pos[j]=pos++;
                batch.n_seq_id[j]=1;
                batch.seq_id[j][0]=i;
                batch.logits[j]=false;
            }
            ends.push_back(batch.n_tokens-1);
            batch.logits[ends.back()]=true;
        }
        if (keys.empty()) break;
        check(llama_decode(ctx,batch)==0,"decode");
        for (size_t i=0;i<keys.size();i++) {
            auto *p=llama_get_logits_ith(ctx,ends[i]);
            check(p,"missing logits");
            json z=json::array();
            for(size_t j=0;j<sizes[i];j++){
                auto k=choices[offsets[i]+j];
                check(std::isfinite(p[k]),"invalid logits");
                z.push_back(p[k]);
            }
            std::cout<<json::array({keys[i],batch.pos[ends[i]]+1,z})<<'\n';
        }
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
