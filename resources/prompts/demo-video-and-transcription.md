Demo: https://www.youtube.com/watch?v=5FoeeRnpBV8

Description:

This video demonstrates a step-driven GitLab Runner architecture that replaces the monolithic executor framework with composable gRPC step plugins. Building on other work to convert all runner phases into a single sequence of steps (wrapping user jobs with prepended/postpended steps), this PoC shows how to execute those steps through decoupled components. Step-runner provides intelligent plugin lifecycle management and deduplication, while the demo Kubernetes executor step creates pods and runs jobs end-to-end with existing config.toml compatibility. The architecture includes extension points for user-written policy steps that remain decoupled from execution logic. This reuses the same gRPC-based plugin technology as Fleeting but generalizes it beyond just capacity management to decouple the entire execution framework into user-extensible components, empowering users to solve their own problems by writing custom executors, policies, and execution workflows while supporting everything GitLab Runner does today and leaving room for future innovation.

Transcript:

0:01
Hey, I'm Joe Bernett on the Runner team. I want to show you a proof of concept that I I built out. This is a um a
0:08
little demo that is going to run a job in Kubernetes cluster, but it's going to
0:14
do it in an unusual way. So, I'm going to show you just going to show you the thing running and then I'm going to
0:20
unpack it a little bit and show you the code path that we took and what it is that's interesting about this to me. Um,
0:27
so for starters, here's my little Hello Runner project, right? It has an image,
0:33
has a couple of steps. Notice these are native steps, so I use the run keyword. Um, the sleep is just so I can have
0:39
enough time to gather logs. U, that's pretty much it. That's not the interesting part. Um, I'm going to tell
0:46
you I'm gonna I'm about to run this. Okay. So if I say uh CI run
0:53
and look at the status, I'm going to follow these logs. But the pipeline, the job hasn't started yet cuz I'm going to
1:00
run gitlab runner locally on my machine. I'm going to start two services. I'm going to start gitlab runner and I'm
1:06
going to start steprunner right here on my laptop. When I start them, things are going to go kind of fast. So I want to
1:12
kind of explain to you what you're looking at here first. So for starters um I said this is as I said this is a
1:18
Kubernetes um this is a Kubernetes job. I want this to run in Kubernetes. So
1:25
from my laptop I've got a cluster that I'm connected to. I'm going to watch it. I'm just going to kind of like watch to
1:31
see what pods show up. It'll show you as I go through their phases etc. Um over
1:36
here on the right hand side I've just got something tailing all the logs. the logs from Steprunner, the logs from
1:41
GitLab Runner, finding pods, tailing their logs, just kind of making sure we can just see the trace across everything
1:49
just for the demo. All right, so I'm going to start these two services, GitLab runner and steprunner. Okay, so
1:55
they started and it picked up that job already. So you can see it's uh running a gRPC step called executive. Um you can
2:05
see it's already created the container which is running. Okay. Um, and it's
2:10
going to this script will collect those logs, too. Uh, it's done. It's done with
2:15
our little sleep. Um, you can see here's the job output. It ran this gRPC step
2:22
executive. It ran my step. Hello. And there's the output. And then it slept
2:27
for a couple seconds. So, it was my steps, but there's this other step on top. Um,
2:35
so you can see here this is the log from the pod. It's it's
2:43
the job. It really actually went into the Kubernetes cluster. So, um, it's a real thing working end to end. Um, let
2:50
me show you what happened. Okay, I'm going to hide my terminal and I'm going
2:57
to take you through a little code walk. So for starters, you saw that you saw the CI config. Now I'm going to show you
3:03
the runner config. Okay, this runner config is a little bit unusual. You'll notice here with the exeutor says step.
3:09
So I made a new a new exeutor. It's kind of a fake exeutor. There's not much to
3:15
it. And I made a new configuration called um step sorry step whatever. Um
3:23
and it points to this local resource. So this is a step reference. Step references can be local or they can be
3:30
remote. So this could easily say like gitlab.com steps something something or executive
3:35
something something at at v1 etc. It doesn't really matter. Um I just brought
3:41
everything here on my laptop so I could work on it. So notice this step. Hello Kubernetes executive step. This is a
3:47
project that I created in my personal namespace. Okay.
3:52
Um I want to show you what that step looks like.
3:57
This is that step. Okay, now this is kind of weird. Look at that. It's a gRPC
4:03
plugin. So, we got a couple weird things going on here. We have an executive that is a step. We have a gRPC plugin. Um,
4:10
let me show you what actually happens. I intercepted this job in the multicomand.
4:16
So, when runner starts up, it starts in multi.go because it runs multiple runners, right? Multiple runner entries.
4:22
So each one of these um has its own configuration, its own token, its own configuration. I grab it here like we
4:30
get the job, right? We set up tracing and then I grab it right off the bat and I'm returning that results, right? So
4:37
I'm skipping all the config, all the building, the phases, like everything
4:42
that GitLab Runner does for the most part. Um I'm skipping, okay? And I'm
4:47
running here instead process job with step. So the first thing that it does
4:53
process job with step is it establishes a connection to stepr runner and that's the other service that I
5:00
started. So this is just running locally on my laptop on a socket. Um it creates the step request. So that means it needs
5:07
to take the job that it got and turn that into steps and it involves a little bit of wrapping. So for starters um when
5:17
I compile the steps so
5:22
the the steps that you've seen in my configuration those are like the CI
5:29
model those are the YAML the user writes we actually compiled that into a proto to go over the wire that's the first
5:34
change that I made in this in this well I made the exeutor I made gRPC steps I
5:39
compiled it in GitLab runner okay so that it'll it'll be easier to manage
5:45
this translation. I compile the user steps, right? So, I get their stuff. Then I create my own sort of wrapper
5:52
step which is um uh which is just basically representing
6:00
the job. So there's um there's a couple things in here. There's the uh the empty
6:06
spec here. This the interesting thing about this empty spec is this is what would be job outputs, right? So like if
6:12
there's inputs to the job, they would I would def put them here in this in this spec and I would add the inputs to this
6:18
pa payload. But you know we're not implementing job inputs this way right
6:24
now. So um basically I just sort of take um
6:30
I take the configuration. Remember how I mentioned each runner has its own configuration. We grab the whole config
6:36
exactly as it is and we put it as an input. We give the image as an input,
6:41
the list of services, right? We just grab the services um that the user
6:46
requested to run alongside that container. Um and of course the spec and
6:51
the definition are the two, you know, like the the inputs in the body of the job that we compile. Okay. So then I
7:02
um oh here's a very key part. Okay, remember that that step that I pointed
7:08
to that I wanted to to be the exeutor, right? That is here step config, right?
7:16
Um the actual step reference which is called hello Kubernetes exeutor step. Um
7:23
it just puts that reference there exactly as it found in the config
7:28
tunnel. Exactly like that. Okay. and it gives the inputs which is some of those
7:34
things that it pulled from the job and some of the things that it pulled from the config that is necessary to run this
7:41
job. Okay, now it's up to this uh it's up to this step. Okay, that's a
7:49
different step. I'm not going to show you that one yet. So, what is this? What is a gRPC plugin? Well, um, for
7:55
starters, um, it is not just going to exec,
8:04
right? Actually, this is a good example. You can see this is these are some this is one way that steps run, you know,
8:11
today is you can exec something or you can run a series of steps. This is a new way that you can get a sort of more
8:17
advanced way to run a step that lets you have a full step service-like interface
8:22
to interact with the step including streaming logs, debugging etc etc. Um
8:28
these two things here uniquely identify this plugin the binary and the
8:34
configuration. So the init here is that config the runner config right. So this
8:42
the pointing to this to this specific step and having that config uniquely
8:47
identifies it there in the implementation of gRPC steps there's a plug-in manager. So what this plug-in
8:54
manager does is first time it sees this gRPC step if it doesn't have one running
9:01
right now it starts it and it passes in it. Right? So here I have a chance to
9:08
template the initialization of this plugin. So these two things here, the
9:13
init and the plugin are the the key for dduplication of plugins. So if I if I
9:20
have a second call to the same configuration of plugin, right? Same binary, same same init. Um it'll just
9:28
use the same one multiple times, right? So you don't like have an unbounded growing set of of plugins. just um the
9:34
manages the life cycle and then when um steprunner shuts down it can shut down all the plugins gracefully too. Okay.
9:42
Um and then what it does is it actually after it starts that plugin like I
9:48
mentioned the plugin actually serves steprunner interface. Okay. So it actually issues another run request to
9:55
that step. That's the one that we manufactured before right. Um, and
10:02
here actually no, that's not that's not true. This is really this is really layered, so it's easy to lose my place.
10:08
But, um, it's done this way for a reason. Um, it we template a run request, right? This allows us to sort
10:15
of pluck out the pieces of information that we want, put it into a run request
10:21
that we want to issue to the plug-in. So this step lives alongside
10:26
the actual plug-in implementation. Um and that plug-in implementation
10:33
um is here in this uh main the Golang binary. Right? So I'll get that same run
10:40
request here templated. And what it's going to do is it's going to pull those same inputs out. Okay. All right. and
10:48
it's going to execute my steps. Wait, where is it going to
10:53
execute my steps? I haven't showed you where yet. Okay, so the first thing that it does is it it collects all of um
11:00
collects all of my inputs. It creates the pod. Okay, so this is where
11:06
this this this step is the specializes in Kubernetes. So it creates a pod,
11:12
right? And that means that it actually takes the services and the job
11:17
environment variables and it constructs the environment right like there could
11:22
be the user could request a specific memory size etc. That all goes into
11:28
constructing the correct size of a pod. Okay, waits for that pod to come up and once that pod comes up now it executes
11:37
steps in that pod. What would normally happen is it would have an init container that injects steprun just the
11:44
way that we do like with the docker exeutor. It'll put steprunner inside. I short sort created it and I built one
11:49
with steprunner inside already but I don't think that really matters. So now
11:54
we have this pod. It's running steprunner inside. So there's get the runner locally steprunner. I ran this
12:01
gpc step. It created this plugin. I called the plugin with my templated thing. It created the pod. pod now has
12:08
steprunner inside. Now I'm connecting to the pod. The plugin is connecting to the pod and it's going to um create the
12:17
client which is going through the kubernetes exec interface. So it's going to exec in there sort of proxy in just
12:23
the same way that the the docker does um in order to connect to steprunner because that steprunner inside the pod
12:30
is doing exactly the same thing. It's serving on a local socket. construct a request, put the variables in there.
12:37
It's the same thing over and over again. And then finally, um, we're just going to use the steprunner client run and
12:43
follow and we'll follow the logs and and and run this thing. Okay. So, one of the
12:50
interesting things about these gRPC plugins is I could actually set it up to orchestrate it so that it could actually
12:57
um and I it's it's serving all these APIs, right? It's serving follow logs, follow status. If it when we have a
13:04
debug API, it'll serve that. I can connect those to the client as well. Like I can make it a lot more um
13:11
concurrent um and and allow the connection between
13:16
each of these steps to bridge seamlessly into the Kubernetes cluster. But it runs
13:21
etc etc. Okay. Um yeah, this is just about actually creating that connect
13:27
that that client um just machinations around Kubernetes. Exactly.
13:34
Okay. So I showed you um I showed you
13:40
running that step, but there's something else that I added into the configuration
13:45
here. Um you'll notice that there's this step which took over the role of
13:51
Kubernetes exeutor, right? So we sort of I um reimplemented the Kubernetes
13:57
exeutor in here but without any of the phases. The reason we don't need the phases is because we are going to be
14:03
translating all of the existing jobs phases and all into a sequence of steps.
14:09
So that user payload is actually going to get wrapped with the phases represented as steps.
14:15
This doesn't care. It's just steps, right? Okay. So now notice um there's
14:20
this additional configuration that I put in here called runner policy runner Kubernetes policy. So this is a
14:27
configuration specifically to c the kubernetes type uh um executives
14:34
and I gave it this thing called a pod filter step. Now this is a step that is
14:40
responsible for enforcing policy on pods. So there's this dilemma that we
14:45
run into where users want to configure all kinds of things about Kubernetes and the environment and add things and do
14:53
all this stuff that you can do in Kubernetes at the job level, but we also don't want users to do some things
15:00
because they're too powerful. So the administrator, the runner administrator wants to be able to constrain what the
15:07
user can do um in their job with a pod. So here is a mechanism for the
15:12
administrator, right? This is the runner config. The administrator could add these policy steps in order and which
15:19
can be any step that they want. They and they can use them and configure them to
15:25
s do something for example apply a JSON schema or like pick through the thing and and force you know make don't use
15:31
this image or override or add a container or whatever it is that they need to do to sort of like enforce. We
15:37
may have a default policy that we add to the list that you can override. I don't know. The point is is it's decoupled.
15:44
Okay, that's the important part is it's decoupled. Um, so there's this other
15:50
step here that I created. That's the one I was sort of showing you earlier. This is just a really simple exec and it just
15:56
has a podspec input. It has a schema as an input and it has a
16:03
podspec output. It's just a pod filter, right? And I did this pretty much just
16:09
so that it would um reject any code that didn't satisfy the schema that I wrote
16:15
for it. Um and you can see here that you um configure the schema. So I could take
16:22
the same filter and I could give it my own schema, right? Um pointing to the
16:28
local file resource. I could even um put in an expression here and point to the
16:36
schema that comes with this filter. Uh so there's really nothing constraining
16:41
you here. So to show to just to really drive home the whole pass through nature of this, I want to show you the types
16:47
that that are used in the config. Um
16:53
here this is that policy in Go, right? And this right here, the Kubernetes
17:00
policy settings map is just a string anything map, right? So this
17:07
configuration here just passes through as is. We've seen
17:12
this before with the fleeting interface, right? The fleeting interface has a has a plug-in config section and this allows
17:19
you to to in your runner config have a section which addresses the specific
17:25
plug-in you selected and have that address the specific needs of that
17:30
plugin without coupling with GitLab itself. Right? So, GitLab doesn't actually deserialize that and understand
17:36
it. It just treats it as data and just passes it through. So, this is just pass through. Um and of course you can put
17:44
more than one. So you know like this is this is a feature of the Kubernetes type
17:49
runner. You know we can choose to do this sort of thing with other types etc.
17:56
Since, you know, we're pulling all of this functionality out, I suspect that we could end up with another exeutor,
18:04
which is just like, you know, Docker and um shell, right?
18:11
It's like either you want to run this script, you want to run these steps here or you want to run these steps in a
18:18
container. The only thing, the only difference is we wrap it in another step, right? So that's just a parameter
18:25
that would just be like the local exeutor. The the other executive step we would
18:32
want to have would be the one that runs things autoscale with task scaler and fleeting. And of course that's what's
18:38
known as the that would replace the instance and the docker autoscaler steps. It does the same thing. It just
18:45
autoscales something right once you get that connection back. uses SSH to bridge into it just like you know we do with
18:52
the docker autoscaler now connects to steprunner runs the thing it doesn't
18:58
really matter if it's in a docker container or not right those are additional steps that you just wrap it with or not okay so the point is we've
19:06
seen this before this is like using all existing technologies you know the path configuration the plugins it's the same
19:13
framework hashy core it um go plugins it's just a lot more generic, right? And
19:20
it's all based on the same steps interface. Uh but why like why do this? Like what's
19:28
the point? Um first of all, it gives us uh more
19:34
control over versioning the executives. Okay, so notice that this this is the
19:39
runner section, right? It's it it has a token filtered out. It's its own thing
19:45
and it has its own step. So I could add a runner here and I could upgrade the
19:52
version of the Kubernetes step. I could have one runner on V1 and I could have one VR runner on V2. And what takes care
19:59
of managing that sort of like um multiple is the G the core gRPC
20:05
mechanism steprunner, right? We're going to have gRPC steps for a lot of different reasons. a lot of the built-in
20:12
steps are going to be um based on gRPC, right? Like it's just another way of um
20:18
decoupling like getting some distance but also keeping that same
20:24
gRPC contract. Um you yeah so you get this versioning
20:29
right and you can have anyone you want. The big point here, right, the point of
20:36
fleeting, the point of steps, the point of using
20:41
steps as executives is all about letting users, letting
20:48
administrators, letting GitLab engineers solve their own problems in his own
20:54
space, right? Whatever you want to do, you should be able to do it.
21:00
And we support a specific set of things but you can add on to that or you can
21:07
extend that having those seamless extension plants like fleeting right you can we have three plugins we support for
21:14
the major cloud providers but you can write your own and people have and it's very powerful way to allow them to get
21:21
the maximum benefit from the core of GitLab runner but for whatever
21:27
environment they have right that adaptability And the same thing goes here. So now
21:32
actually right here in the um in the configuration I can bring my own
21:38
exeutor. So this is also a replacement to the custom executive right if you
21:43
look at it right it's the custom exeutor just through a gRPC interface which happens to be a steps right so um this
21:53
brings everything together all the different executive groups on one interface. So now my custom executive
21:59
also can support steps natively, right? My custom exeutor can support um all the
22:08
same log streaming dynamic uh secrets masking etc. Right? Because it's all
22:15
steps native. Um I mentioned debugging earlier, right? One of the challenging
22:21
things about CI is you can't get in there. when it's local, I could just, you know, get my hands on it. But once
22:27
it's in CI, if it's there's something unique in CI, like the token, specific permissions of the token. I I had dealt
22:33
with this the other day. It was a huge pain. Uh it would only fail in CI because the the permissions of the job
22:40
token, it's hard to get in there. So the the we're going to add a debug API to
22:46
the gRPC interface so that you can connect and you can add break points to
22:51
anywhere in the um execution tree, right? And you can step and that
22:57
breakpoints and stepping context can bridge gRPC calls, right? Each participating server
23:04
sends that information forward. So I could connect to the executive and I
23:10
could step into the job environment and I could step into the container or I
23:16
could step into the pod and I could step through the individual things that happen inside the pod. So all the way
23:24
from the you know all the way from pretty much the job response I can trace
23:29
and w and follow through the execution of exactly how the environment was set up exactly how it was used what happened
23:36
inside of it. Um, and uh, you know, like it's not very far to to jump into a
23:43
reppel at that point, you know, like you could just drop into a ripple, type something in, play with it, see what's
23:48
there, right? Like the whole point is um to let you access the job environment
23:56
and the job as the with the full set of developer tools. Of course, we're not
24:02
going to let end users connect to the debug API on the manager, right? That would give you root, but we would allow
24:10
them to connect to the debug API on their jobs. Um, so you can jump in at
24:15
any point in this chain. Um so additionally
24:23
the one of the benefits of unpacking the built-in exeutors into steps is it lets
24:29
us kind of tackle the versioning the or sorry not the version the configuration
24:34
problem of steps or sorry of runner iteratively. So right now runner has a
24:42
huge configuration service. It's got like all the different things for all the executives and about half of it is
24:49
all the things for all of Kubernetes, right? Like it's this big configuration and it's really hard because there's not
24:56
really good validation and it's hard to do this thing that you know to help with
25:02
Kubernetes because does you know it doesn't answer some of the questions about VMs and it's hard over here you
25:08
know there's it's difficult to unpack it. We haven't made a lot of progress here but as you could see with when it
25:14
comes to configuration when we can address the
25:20
um exeutor specifically we can give it configuration and we can
25:25
externalize configuration. So I could if we if for example maybe we decide what
25:31
we really need for Kubernetes exeutor is JavaScript right maybe we want to write
25:37
JavaScript because we just need a full-blown language to enforce the policy we want you can come up with your
25:43
own either JavaScript or DSL or whatever configuration works for the Kubernetes
25:49
problem space right make a file right make that configuration you you don't you don't
25:55
have to embed it in the tomble you good, right? Like, you know, if it's convenient, we could put it in the TOML
26:01
and pass it through or you could put it in its own file and you could just point to it like this JSON schema here. Um, so
26:08
yeah, I mostly this is about getting a little bit of decoupling and latitude,
26:14
escape hatches and uniformity through the whole job execution life cycle. So
26:20
the proposal here is we know that we want plugins for
26:25
executives Right? We want that escape patch. We want more control, you know,
26:32
um, but we also have plugins for steps and
26:37
we're going to have to manage the life cycle for this. Let's make it the same thing. So, we use the same mechanism.
26:43
Okay. Um, yeah. So, that's that's what makes this so exciting to me is like
26:49
this is the next this is the next big chunk of unpacking. Like you'll notice
26:55
that I didn't have to deal with the abstraction or the sort of binding of
27:03
the config because what what happens inside GitLab right now is you make a build and which is sort of the
27:09
combination of the the job response and the config into this build object and
27:14
you call it with this multiple phases like it's gotten really twisted and
27:19
weird, right? we could just set that aside and just represent everything as
27:25
steps. Um, so then what what next? So the the
27:30
the epic that I've sort of set up and that we're starting to get into now is
27:36
seamlessly taking all the jobs everyone's running now that are scripts,
27:44
translating those into steps. Okay, so it's got to be backwards compatible. So we're going to take like a script that
27:50
you've written as it is. You users don't have to change their job. Take the script that you've written. We're going
27:56
to put it as an inquate to a special backwards compatible script step. Take all the job and variables, export them
28:02
as environment variables just like you're used to, and we're going to pass that over gRPC. So we're going to take
28:08
the script, the services, Docker setup if you need it, all the phases,
28:14
artifacts, everything. We're just going to compile it all into this list of steps. I'm going to send that over the gRPC. So that's the that's the sort of
28:22
piece that we've we're embarking on the back end, right? To sort of transform the steps ex transform runner into using
28:30
across the board the steps execution model which gives us that nice gRPC interface for reconnection for streaming
28:38
etc. This is separate from the steps product. Right? You'll notice that I have my run keyword there. That was me
28:45
explicitly saying here's my steps, right? But we're going to translate those in the back. Um
28:52
the next thing is once you have that payload, right? If you're translating or if you make them explicitly, then we get
28:58
to this demo today. Right? Right now I have all I have is steps. All I need to
29:03
do is create an environment. It doesn't have to be this complicated. We don't have to hardcode phases in the config
29:09
build object, right? we just here's the config that I know about here's the job that you know here
29:17
and here's the steps right that's it so um yeah I think that this
29:25
is worth kind of experimenting with because we can build it alongside what we have now like you could just take
29:31
what I did here make this other executive and if you say right executive step then you get this right it can be a
29:40
beta thing that lives alongside the built-in executives. Um, so that's where
29:45
I want to start. Maybe um, I have someone who's interested in like experimenting with this to unlock some
29:51
of their native cases around the custom executing
30:00
with it. At some point, right, when we're like, wow, we have these steps that do what the Kubernetes executive
30:06
is. How do we migrate? You can when someone says step executive
30:12
equals Kubernetes, right? You can just translate that into the step. You see like you could just sort of do this
30:18
little part for them. So we have a way to seamlessly also migrate existing
30:24
runner configuration to the steps model as well. So we have a way to migrate users jobs to a steps execution model.
30:32
We have a way to migrate uh runner configuration seamlessly to steps
30:37
execution. Um and then it becomes just a thin wrapper. If you could see here in
30:44
multi like you know it's just that and at that point GitLab could just build
30:51
that step and push it right you know like you could choose to to do this in a different way or it could push just the
30:57
steps to you know another entity that distributes the work right unlocks a lot
31:03
of things. So this is the sort of a a preview of what I think will be the next
31:08
big thing in our evolution of into of GitLab Runner into a decoupled
31:14
decomposed do-it-yourself kind of um execution model. So thanks for watching
31:20
this. Um I'm going to push the code so you can take a look at it. I'm going to
31:25
make a blueprint to represent this so we can talk about it and review it like um
31:30
not every we don't have to do things exactly the way that I've showed here but the idea I think is pretty powerful.
31:36
So I have a blueprint of some code and there's this video. So um yeah thanks a lot for watching and um yeah pretty
31:43
excited about this. Bye.