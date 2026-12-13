#include "protocol.hpp"
#include <arpa/inet.h>
#include <sys/signalfd.h>
#include <signal.h>
#include <unistd.h>
#include <poll.h>
#include <cerrno>
#include <iostream>
#include <utility>
#include <thread>
#include <chrono>

class FD {
    int fd;
public:
    explicit FD(int n=-1): fd(n) {}
    ~FD() { if(fd>=0) close(fd); }
    FD(const FD&)=delete;
    FD& operator=(const FD&)=delete;
    FD(FD&& other) noexcept: fd(std::exchange(other.fd,-1)) {}
    FD& operator=(FD&& other) noexcept {
        FD tmp(std::move(other));
        std::swap(tmp.fd,fd);
        return *this;
    }
    int get() const { return fd; }
};

bool retry() { return errno==EAGAIN || errno==EINTR || errno==EWOULDBLOCK; }

int main(int argc,char** argv) {
    std::string mode = argc>1 ? argv[1] : "graceful";
    if(mode!="graceful" && mode!="delayed" && mode!="unready") return 2;
    sigset_t mask;
    sigemptyset(&mask);
    sigaddset(&mask,SIGTERM);
    if(sigprocmask(SIG_BLOCK,&mask,nullptr)) return 1;
    FD sig(signalfd(-1,&mask,SFD_NONBLOCK|SFD_CLOEXEC));
    FD listener(socket(AF_INET,SOCK_STREAM|SOCK_NONBLOCK|SOCK_CLOEXEC,0)), client;
    sockaddr_in addr{};
    addr.sin_family=AF_INET;
    addr.sin_port=htons(8080);
    int yes=1;
    if(sig.get()<0 || setsockopt(listener.get(),SOL_SOCKET,SO_REUSEADDR,&yes,sizeof yes)
       || bind(listener.get(),reinterpret_cast<sockaddr*>(&addr),sizeof addr)
       || listen(listener.get(),8)) { perror("startup"); return 1; }
    Protocol p;
    bool eof=false;
    if(mode!="unready") std::cout<<"READY"<<std::endl;
    for(;;) {
        short events=p.output.empty()?POLLIN:POLLOUT;
        pollfd fds[]={{sig.get(),POLLIN,0},{client.get()<0?listener.get():-1,POLLIN,0},
                      {client.get(),events,0}};
        if(poll(fds,3,-1)<0) { if(errno==EINTR) continue; return 1; }
        if(fds[0].revents) {
            signalfd_siginfo info{};
            if(read(sig.get(),&info,sizeof info)!=sizeof info) return 1;
            std::cout<<"TERM_RECEIVED"<<std::endl;
            if(mode=="delayed") std::this_thread::sleep_for(std::chrono::seconds(8));
            client=FD();
            listener=FD();
            std::cout<<"EXIT_CLEAN"<<std::endl;
            return 0;
        }
        if(fds[1].revents) {
            client=FD(accept4(listener.get(),nullptr,nullptr,SOCK_NONBLOCK|SOCK_CLOEXEC));
            if(client.get()<0 && !retry() && errno!=ECONNABORTED) return 1;
            p=Protocol{};
            eof=false;
        }
        short ev=fds[2].revents;
        bool drop=ev&(POLLERR|POLLNVAL);
        if(ev&POLLIN) {
            char buf[1024];
            auto n=recv(client.get(),buf,sizeof buf,0);
            if(n<0 && !retry()) drop=true;
            eof=n==0;
            for(int i=0;i<n;i++) if(!p.feed(buf[i])) { drop=true; break; }
            if(mode=="unready") p.output.clear();
        }
        if(ev&POLLOUT) {
            auto n=send(client.get(),p.output.data(),p.output.size(),MSG_NOSIGNAL);
            if(n>0) p.output.erase(0,n);
            else if(n==0 || !retry()) drop=true;
        }
        if(drop || eof || (ev&POLLHUP)) client=FD();
    }
}
