/* Bounded log buffering for the small Echo Linux supervisors. No threads,
 * Go runtime, or persistent temporary files are needed. The child keeps its
 * own process name and the supervisor receives its original exit status. */
#define _POSIX_C_SOURCE 200809L
#include <ctype.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <poll.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>
#ifdef __linux__
#include <sys/prctl.h>
#endif

#define BUFFER_BYTES (128 * 1024)
#define FILE_BYTES (1024 * 1024)
#define DEFAULT_FLUSH_MS 300000
#define RETRY_MS 5000

static volatile sig_atomic_t child_pid;
static unsigned char pending[BUFFER_BYTES];
static size_t pending_bytes;
static uint64_t dropped_bytes;
static int64_t retry_at;
static const char *log_path;

static int64_t now_ms(void) {
    struct timespec t;
    if (clock_gettime(CLOCK_MONOTONIC, &t) != 0) return 0;
    return (int64_t)t.tv_sec * 1000 + t.tv_nsec / 1000000;
}

static void forward_signal(int sig) {
    int saved = errno;
    if (child_pid > 0) kill(-(pid_t)child_pid, sig);
    errno = saved;
}

static int write_all(int fd, const void *data, size_t size, size_t *written) {
    const unsigned char *p = data;
    *written = 0;
    while (*written < size) {
        ssize_t n = write(fd, p + *written, size - *written);
        if (n < 0 && errno == EINTR) continue;
        if (n == 0) { errno = EIO; return -1; }
        if (n < 0) return -1;
        *written += (size_t)n;
    }
    return 0;
}

static int flush_log(int final) {
    if (pending_bytes == 0 && dropped_bytes == 0) return 0;
    if (!final && now_ms() < retry_at) return -1;
    int flags = O_WRONLY | O_APPEND | O_CREAT;
#ifdef O_NOFOLLOW
    flags |= O_NOFOLLOW;
#endif
    int fd = open(log_path, flags, 0600);
    struct stat st;
    if (fd < 0) goto failed;
    if (fstat(fd, &st) != 0) goto close_failed;
    if (!S_ISREG(st.st_mode)) { errno = EINVAL; goto close_failed; }
    if ((st.st_mode & 0777) != 0600 && fchmod(fd, 0600) != 0) goto close_failed;
    /* Reopen on every batch: inherited log rotation can truncate or rename a
     * file without leaving this process appending to an abandoned inode. */
    if (st.st_size > 0 && (uint64_t)st.st_size + pending_bytes + 128 > FILE_BYTES) {
        close(fd);
        fd = -1;
        size_t size = strlen(log_path) + 3;
        char *old = malloc(size);
        if (old == NULL) { errno = ENOMEM; goto failed; }
        snprintf(old, size, "%s.1", log_path);
        int result = rename(log_path, old);
        free(old);
        if (result != 0) goto failed;
        fd = open(log_path, flags, 0600);
        if (fd < 0) goto failed;
        if (fstat(fd, &st) != 0) goto close_failed;
        if (!S_ISREG(st.st_mode)) { errno = EINVAL; goto close_failed; }
    }
    size_t written;
    if (dropped_bytes) {
        char notice[128];
        int n = snprintf(notice, sizeof notice,
                         "tater-log: storage unavailable; discarded %llu buffered bytes\n",
                         (unsigned long long)dropped_bytes);
        if (write_all(fd, notice, (size_t)n, &written) != 0) goto close_failed;
        dropped_bytes = 0;
    }
    int result = write_all(fd, pending, pending_bytes, &written);
    if (written) {
        pending_bytes -= written;
        memmove(pending, pending + written, pending_bytes);
    }
    if (result != 0 || fsync(fd) != 0) goto close_failed;
    close(fd);
    retry_at = 0;
    return 0;

close_failed:
    {
        int saved = errno;
        close(fd);
        errno = saved;
    }
failed:
    fprintf(stderr, "tater-log: cannot save %s: %s\n", log_path, strerror(errno));
    retry_at = now_ms() + RETRY_MS;
    return -1;
}

static int important_word(const char *word) {
    return strcmp(word, "warn") == 0 || strcmp(word, "warning") == 0 ||
           strcmp(word, "error") == 0 || strcmp(word, "failed") == 0 ||
           strcmp(word, "failure") == 0 || strcmp(word, "fatal") == 0 ||
           strcmp(word, "panic") == 0 || strcmp(word, "unavailable") == 0 ||
           strcmp(word, "denied") == 0 || strcmp(word, "refused") == 0 ||
           strcmp(word, "timeout") == 0 || strcmp(word, "rejected") == 0 ||
           strcmp(word, "cannot") == 0 || strcmp(word, "unable") == 0 ||
           strcmp(word, "invalid") == 0 || strcmp(word, "corrupt") == 0;
}

static void buffer_output(const unsigned char *data, size_t size) {
    /* Carry a token and severity across pipe reads. Ordinary counters such as
     * errors=0 and last_error fields do not become error-severity messages. */
    static char word[24];
    static size_t word_bytes;
    static int important;
    for (size_t i = 0; i < size; i++) {
        unsigned char ch = data[i];
        if (pending_bytes == BUFFER_BYTES) {
            flush_log(0);
            if (pending_bytes == BUFFER_BYTES) {
                memmove(pending, pending + BUFFER_BYTES / 2, BUFFER_BYTES / 2);
                pending_bytes = BUFFER_BYTES / 2;
                dropped_bytes += BUFFER_BYTES / 2;
            }
        }
        pending[pending_bytes++] = ch;
        if (isalnum(ch) || ch == '_') {
            if (word_bytes < sizeof word - 1) word[word_bytes] = (char)tolower(ch);
            if (word_bytes < sizeof word) word_bytes++;
        } else {
            if (word_bytes < sizeof word) {
                word[word_bytes] = '\0';
                important |= important_word(word);
            }
            word_bytes = 0;
        }
        if (ch == '\n') {
            if (important) flush_log(0);
            important = 0;
        }
    }
    /* Native helpers can emit a flushed error without a trailing newline. */
    if (important) flush_log(0);
}

int main(int argc, char **argv) {
    if (argc < 3) {
        fprintf(stderr, "usage: tater-log LOGFILE PROGRAM [ARGUMENTS...]\n");
        return 2;
    }
    log_path = argv[1];
    int64_t interval = DEFAULT_FLUSH_MS;
    const char *value = getenv("TATER_LOG_FLUSH_MS");
    if (value && *value) {
        char *end;
        long n = strtol(value, &end, 10);
        if (*end || n < 100 || n > 3600000) {
            fprintf(stderr, "tater-log: TATER_LOG_FLUSH_MS must be 100..3600000\n");
            return 2;
        }
        interval = n;
    }
    int output[2];
    if (pipe(output) != 0) { perror("tater-log: pipe"); return 1; }
    /* Block shutdown while fork/setpgid publishes the child's process group;
     * a signal during this window is delivered after it can be forwarded. */
    sigset_t blocked, previous;
    sigemptyset(&blocked);
    sigaddset(&blocked, SIGTERM); sigaddset(&blocked, SIGINT);
    sigaddset(&blocked, SIGHUP); sigaddset(&blocked, SIGQUIT);
    sigprocmask(SIG_BLOCK, &blocked, &previous);
    struct sigaction action;
    memset(&action, 0, sizeof action);
    action.sa_handler = forward_signal;
    sigemptyset(&action.sa_mask);
    sigaction(SIGTERM, &action, NULL); sigaction(SIGINT, &action, NULL);
    sigaction(SIGHUP, &action, NULL); sigaction(SIGQUIT, &action, NULL);
    signal(SIGCHLD, SIG_DFL);
    signal(SIGPIPE, SIG_IGN);
    pid_t parent_pid = getpid();
    pid_t pid = fork();
    if (pid < 0) { perror("tater-log: fork"); return 1; }
    if (pid == 0) {
        setpgid(0, 0);
        signal(SIGTERM, SIG_DFL); signal(SIGINT, SIG_DFL);
        signal(SIGHUP, SIG_DFL); signal(SIGQUIT, SIG_DFL);
        signal(SIGPIPE, SIG_DFL);
#ifdef __linux__
        /* A killed/OOM'd logger must not leave a microphone owner behind
         * while init starts a replacement daemon. Check the fork race too. */
        if (prctl(PR_SET_PDEATHSIG, SIGKILL) != 0 || getppid() != parent_pid) _exit(126);
#else
        (void)parent_pid;
#endif
        sigprocmask(SIG_SETMASK, &previous, NULL);
        close(output[0]);
        if (dup2(output[1], STDOUT_FILENO) < 0 || dup2(output[1], STDERR_FILENO) < 0) _exit(126);
        close(output[1]);
        execvp(argv[2], &argv[2]);
        perror("tater-log: exec failed");
        _exit(127);
    }
    child_pid = pid;
    setpgid(pid, pid);
    sigprocmask(SIG_SETMASK, &previous, NULL);
    close(output[1]);
    fcntl(output[0], F_SETFL, fcntl(output[0], F_GETFL) | O_NONBLOCK);
    int64_t next_flush = now_ms() + interval;
    int64_t drain_until = 0;
    int status = 0, reaped = 0, eof = 0;
    while (!eof) {
        struct pollfd p = {output[0], POLLIN, 0};
        int64_t now = now_ms();
        int timeout = (int)(next_flush > now ? next_flush - now : 0);
        /* Check child exit even if a descendant keeps the pipe open. */
        if (timeout > 1000) timeout = 1000;
        int ready = poll(&p, 1, timeout);
        if (ready < 0 && errno != EINTR) break;
        if (ready > 0) {
            unsigned char data[8192];
            ssize_t n = read(output[0], data, sizeof data);
            if (n > 0) buffer_output(data, (size_t)n);
            else if (n == 0) eof = 1;
            else if (errno != EINTR && errno != EAGAIN) break;
        }
        now = now_ms();
        if (now >= next_flush) {
            flush_log(0);
            next_flush = now + interval;
        }
        if (!reaped && waitpid(pid, &status, WNOHANG) == pid) {
            reaped = 1;
            drain_until = now + 2000;
            kill(-pid, SIGTERM);
        }
        if (reaped && now >= drain_until) break;
    }
    close(output[0]);
    flush_log(1);
    if (!reaped) {
        while (waitpid(pid, &status, 0) < 0) {
            if (errno != EINTR) { status = 1 << 8; break; }
        }
    }
    child_pid = 0;
    if (WIFEXITED(status)) return WEXITSTATUS(status);
    if (WIFSIGNALED(status)) return 128 + WTERMSIG(status);
    return 1;
}
