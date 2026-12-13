#include "protocol.hpp"
int main() {
    Protocol p;
    for(char c : std::string("PI")) if(!p.feed(c)) return 1;
    if(!p.output.empty()) return 2;
    for(char c : std::string("NG\nPING\nX\n")) if(!p.feed(c)) return 3;
    if(p.output != "PONG\nPONG\nERR\n") return 4;
    for(int i=0;i<64;i++) if(!p.feed('x')) return 5;
    return p.feed('x') ? 6 : 0;
}
